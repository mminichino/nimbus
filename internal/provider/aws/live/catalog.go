// SPDX-License-Identifier: GPL-3.0-only

package live

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	v4 "github.com/aws/aws-sdk-go-v2/aws/signer/v4"
	"github.com/aws/aws-sdk-go-v2/service/ec2"
	ec2types "github.com/aws/aws-sdk-go-v2/service/ec2/types"

	"github.com/mminichino/nimbus/internal/catalog"
	"github.com/mminichino/nimbus/internal/provider"
)

type awsCatalog struct {
	c          *Cloud
	httpClient *http.Client
	mu         sync.Mutex
	machines   map[string][]provider.MachineType // keyed by region+"|"+joinedZones
}

func newAWSCatalog(c *Cloud) *awsCatalog {
	return &awsCatalog{
		c:          c,
		httpClient: &http.Client{Timeout: 20 * time.Second},
		machines:   map[string][]provider.MachineType{},
	}
}

func (a *awsCatalog) Regions(ctx context.Context) ([]provider.Region, error) {
	out, err := a.c.ec2.DescribeRegions(ctx, &ec2.DescribeRegionsInput{})
	if err != nil {
		return nil, mapAWSError(err)
	}
	res := make([]provider.Region, 0, len(out.Regions))
	for _, r := range out.Regions {
		if r.RegionName == nil {
			continue
		}
		res = append(res, provider.Region{
			Name:        *r.RegionName,
			DisplayName: *r.RegionName,
			HasZones:    true,
		})
	}
	sort.Slice(res, func(i, j int) bool { return res[i].Name < res[j].Name })
	return res, nil
}

func (a *awsCatalog) Zones(ctx context.Context, region string) ([]provider.Zone, error) {
	client := a.c.ec2ForRegion(region)
	out, err := client.DescribeAvailabilityZones(ctx, &ec2.DescribeAvailabilityZonesInput{
		Filters: []ec2types.Filter{
			{Name: aws.String("zone-type"), Values: []string{"availability-zone"}},
		},
	})
	if err != nil {
		return nil, mapAWSError(err)
	}
	var res []provider.Zone
	for _, z := range out.AvailabilityZones {
		if z.ZoneName == nil {
			continue
		}
		res = append(res, provider.Zone{
			Name:      *z.ZoneName,
			Available: z.State == ec2types.AvailabilityZoneStateAvailable,
		})
	}
	sort.Slice(res, func(i, j int) bool { return res[i].Name < res[j].Name })
	return res, nil
}

func (a *awsCatalog) ResolveImage(ctx context.Context, region string, osSpec provider.OSSpec) (provider.ImageRef, error) {
	if region == "" {
		region = a.c.region
	}
	arch := string(osSpec.Arch)
	if arch == "" {
		arch = "amd64"
	}
	entry, err := catalog.LookupOS(strings.ToLower(osSpec.Distro), osSpec.Version, arch)
	if err != nil {
		return provider.ImageRef{}, err
	}

	client := a.c.ec2ForRegion(region)
	var amiID string
	if entry.AWS.SSMParameter != "" {
		id, ssmErr := a.getSSMParameter(ctx, region, entry.AWS.SSMParameter)
		if ssmErr == nil && strings.HasPrefix(id, "ami-") {
			amiID = id
		}
	}

	var img ec2types.Image
	if amiID != "" {
		out, err := client.DescribeImages(ctx, &ec2.DescribeImagesInput{
			ImageIds: []string{amiID},
		})
		if err != nil {
			return provider.ImageRef{}, mapAWSError(err)
		}
		if len(out.Images) == 0 {
			return provider.ImageRef{}, fmt.Errorf("aws image %s not found in %s", amiID, region)
		}
		img = out.Images[0]
	} else {
		ec2Arch := "x86_64"
		if arch == "arm64" {
			ec2Arch = "arm64"
		}
		owner := entry.AWS.Owner
		pattern := entry.AWS.NamePattern
		if owner == "" && strings.EqualFold(entry.Distro, "ubuntu") {
			owner = "099720109477" // Canonical
			pattern = fmt.Sprintf("ubuntu/images/hvm-ssd-gp3/ubuntu-*-%s-amd64-server-*", entry.Version)
		}
		out, err := client.DescribeImages(ctx, &ec2.DescribeImagesInput{
			Owners: []string{owner},
			Filters: []ec2types.Filter{
				{Name: aws.String("name"), Values: []string{pattern}},
				{Name: aws.String("architecture"), Values: []string{ec2Arch}},
				{Name: aws.String("state"), Values: []string{"available"}},
				{Name: aws.String("root-device-type"), Values: []string{"ebs"}},
			},
		})
		if err != nil {
			return provider.ImageRef{}, mapAWSError(err)
		}
		if len(out.Images) == 0 {
			return provider.ImageRef{}, fmt.Errorf("no AWS AMI found for %s %s (%s) in %s", entry.Distro, entry.Version, arch, region)
		}
		sort.Slice(out.Images, func(i, j int) bool {
			return aws.ToString(out.Images[i].CreationDate) > aws.ToString(out.Images[j].CreationDate)
		})
		img = out.Images[0]
	}

	created, _ := time.Parse(time.RFC3339, aws.ToString(img.CreationDate))
	sshUser := entry.SSHUser["aws"]
	if sshUser == "" {
		sshUser = "ubuntu"
	}
	return provider.ImageRef{
		ID:        aws.ToString(img.ImageId),
		Name:      aws.ToString(img.Name),
		CreatedAt: created,
		SSHUser:   sshUser,
		Arch:      arch,
	}, nil
}

func (a *awsCatalog) getSSMParameter(ctx context.Context, region, paramName string) (string, error) {
	creds, err := a.c.awsCfg.Credentials.Retrieve(ctx)
	if err != nil {
		return "", err
	}
	payload, err := json.Marshal(map[string]any{"Name": paramName})
	if err != nil {
		return "", err
	}
	endpoint := fmt.Sprintf("https://ssm.%s.amazonaws.com/", region)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(payload))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/x-amz-json-1.1")
	req.Header.Set("X-Amz-Target", "AmazonSSM.GetParameter")

	sum := sha256.Sum256(payload)
	signer := v4.NewSigner()
	if err := signer.SignHTTP(ctx, creds, req, hex.EncodeToString(sum[:]), "ssm", region, time.Now().UTC()); err != nil {
		return "", err
	}
	resp, err := a.httpClient.Do(req)
	if err != nil {
		return "", err
	}
	defer func() { _ = resp.Body.Close() }()
	body, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("ssm GetParameter %s: HTTP %d: %s", paramName, resp.StatusCode, strings.TrimSpace(string(body)))
	}
	var out struct {
		Parameter struct {
			Value string `json:"Value"`
		} `json:"Parameter"`
	}
	if err := json.Unmarshal(body, &out); err != nil {
		return "", err
	}
	return strings.TrimSpace(out.Parameter.Value), nil
}

func (a *awsCatalog) Shapes(ctx context.Context, region string, zones []string, req provider.ShapeQuery) ([]provider.ShapeOption, error) {
	ms, err := a.machinesFor(ctx, region, zones)
	if err != nil {
		return nil, err
	}
	return catalog.FilterShapeGrid(ms, zones, len(zones) != 1, req)
}

func (a *awsCatalog) SelectMachine(ctx context.Context, region string, zones []string, shape provider.Shape, osSpec provider.OSSpec) (provider.MachineSelection, error) {
	ms, err := a.machinesFor(ctx, region, zones)
	if err != nil {
		return provider.MachineSelection{}, err
	}
	arch := string(osSpec.Arch)
	if arch == "" {
		arch = "amd64"
	}
	entry, err := catalog.LookupOS(strings.ToLower(osSpec.Distro), osSpec.Version, arch)
	requireV3 := err == nil && entry.RequiresX86v3
	return catalog.SelectMachine(ms, shape, zones, catalog.SelectOptions{
		Cloud:     "aws",
		CPUVendor: "any",
		MultiAZ:   len(zones) != 1,
		RequireV3: requireV3,
	})
}

func (a *awsCatalog) StoragePlan(_ context.Context, _ string, _ []string, mt provider.MachineType, st provider.StorageSpec) (provider.StoragePlan, error) {
	return catalog.PlanStorage("aws", mt, st)
}

func (a *awsCatalog) Quotas(ctx context.Context, region string) (provider.QuotaView, error) {
	if region == "" {
		region = a.c.region
	}
	client := a.c.ec2ForRegion(region)
	qv := provider.QuotaView{
		VPCs: 5, // AWS default VPCs-per-region limit unless Service Quotas reports otherwise
		Raw:  map[string]int{},
	}

	// Count existing VPCs in the region.
	vpcsOut, err := client.DescribeVpcs(ctx, &ec2.DescribeVpcsInput{})
	if err != nil {
		qv.Partial = true
		qv.VPCs = 0
	} else {
		qv.VPCsUsed = len(vpcsOut.Vpcs)
		qv.Raw["vpcsUsed"] = qv.VPCsUsed
	}

	// Best-effort Service Quotas lookup for VPCs per region (L-F678F1CE) and Standard On-Demand vCPUs (L-1216C47A).
	if vpcLim, qErr := a.getServiceQuota(ctx, region, "vpc", "L-F678F1CE"); qErr == nil && vpcLim > 0 {
		qv.VPCs = vpcLim
		qv.Raw["vpcsLimit"] = vpcLim
	} else {
		qv.Partial = true
	}
	if vcpuLim, qErr := a.getServiceQuota(ctx, region, "ec2", "L-1216C47A"); qErr == nil && vcpuLim > 0 {
		qv.VCPUOnDemand = vcpuLim
		qv.Raw["vcpuLimit"] = vcpuLim
		// Count running/pending vCPUs only when we have a vCPU limit to compare against.
		instOut, iErr := client.DescribeInstances(ctx, &ec2.DescribeInstancesInput{
			Filters: []ec2types.Filter{
				{Name: aws.String("instance-state-name"), Values: []string{"pending", "running"}},
			},
		})
		if iErr == nil {
			used := 0
			for _, res := range instOut.Reservations {
				for _, inst := range res.Instances {
					if inst.CpuOptions != nil && inst.CpuOptions.CoreCount != nil && inst.CpuOptions.ThreadsPerCore != nil {
						used += int(*inst.CpuOptions.CoreCount * *inst.CpuOptions.ThreadsPerCore)
					}
				}
			}
			qv.VCPUUsed = used
			qv.Raw["vcpuUsed"] = used
		} else {
			qv.Partial = true
			qv.VCPUOnDemand = 0
		}
	}
	return qv, nil
}

func (a *awsCatalog) getServiceQuota(ctx context.Context, region, serviceCode, quotaCode string) (int, error) {
	creds, err := a.c.awsCfg.Credentials.Retrieve(ctx)
	if err != nil {
		return 0, err
	}
	payload, err := json.Marshal(map[string]any{
		"ServiceCode": serviceCode,
		"QuotaCode":   quotaCode,
	})
	if err != nil {
		return 0, err
	}
	endpoint := fmt.Sprintf("https://servicequotas.%s.amazonaws.com/", region)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(payload))
	if err != nil {
		return 0, err
	}
	req.Header.Set("Content-Type", "application/x-amz-json-1.1")
	req.Header.Set("X-Amz-Target", "ServiceQuotasV20190624.GetServiceQuota")
	sum := sha256.Sum256(payload)
	signer := v4.NewSigner()
	if err := signer.SignHTTP(ctx, creds, req, hex.EncodeToString(sum[:]), "servicequotas", region, time.Now().UTC()); err != nil {
		return 0, err
	}
	resp, err := a.httpClient.Do(req)
	if err != nil {
		return 0, err
	}
	defer func() { _ = resp.Body.Close() }()
	body, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != http.StatusOK {
		return 0, fmt.Errorf("servicequotas HTTP %d", resp.StatusCode)
	}
	var out struct {
		Quota struct {
			Value float64 `json:"Value"`
		} `json:"Quota"`
	}
	if err := json.Unmarshal(body, &out); err != nil {
		return 0, err
	}
	return int(out.Quota.Value), nil
}

func (a *awsCatalog) machinesFor(ctx context.Context, region string, zones []string) ([]provider.MachineType, error) {
	if region == "" {
		region = a.c.region
	}
	zCopy := append([]string(nil), zones...)
	sort.Strings(zCopy)
	cacheKey := region + "|" + strings.Join(zCopy, ",")

	a.mu.Lock()
	if cached, ok := a.machines[cacheKey]; ok {
		a.mu.Unlock()
		return cached, nil
	}
	a.mu.Unlock()

	client := a.c.ec2ForRegion(region)

	// Collect preferred family wildcard filters (e.g. "m8i.*", "m7i.*") from catalog/families.yaml.
	familyPatterns := preferredAWSFamilyPatterns()

	// 1. Discover which instance types are offered in each requested zone.
	zonesByType := map[string][]string{}
	offerFilters := []ec2types.Filter{
		{Name: aws.String("instance-type"), Values: familyPatterns},
	}
	if len(zCopy) > 0 {
		offerFilters = append(offerFilters, ec2types.Filter{Name: aws.String("location"), Values: zCopy})
	}
	offPag := ec2.NewDescribeInstanceTypeOfferingsPaginator(client, &ec2.DescribeInstanceTypeOfferingsInput{
		LocationType: ec2types.LocationTypeAvailabilityZone,
		Filters:      offerFilters,
	})
	for offPag.HasMorePages() {
		page, err := offPag.NextPage(ctx)
		if err != nil {
			return nil, mapAWSError(err)
		}
		for _, off := range page.InstanceTypeOfferings {
			t := string(off.InstanceType)
			loc := aws.ToString(off.Location)
			if t != "" && loc != "" {
				zonesByType[t] = append(zonesByType[t], loc)
			}
		}
	}

	if len(zonesByType) == 0 {
		return nil, fmt.Errorf("no matching AWS instance types offered in %s %v", region, zCopy)
	}

	// 2. Describe instance type specs (vCPU, memory, arch, EBS bandwidth).
	var typeNames []ec2types.InstanceType
	for t := range zonesByType {
		typeNames = append(typeNames, ec2types.InstanceType(t))
	}
	sort.Slice(typeNames, func(i, j int) bool { return typeNames[i] < typeNames[j] })

	var result []provider.MachineType
	const batchSize = 90
	for start := 0; start < len(typeNames); start += batchSize {
		end := start + batchSize
		if end > len(typeNames) {
			end = len(typeNames)
		}
		out, err := client.DescribeInstanceTypes(ctx, &ec2.DescribeInstanceTypesInput{
			InstanceTypes: typeNames[start:end],
		})
		if err != nil {
			return nil, mapAWSError(err)
		}
		for _, it := range out.InstanceTypes {
			name := string(it.InstanceType)
			if it.VCpuInfo == nil || it.VCpuInfo.DefaultVCpus == nil || it.MemoryInfo == nil || it.MemoryInfo.SizeInMiB == nil {
				continue
			}
			arch := "amd64"
			if it.ProcessorInfo != nil && len(it.ProcessorInfo.SupportedArchitectures) > 0 {
				hasX86 := false
				for _, sa := range it.ProcessorInfo.SupportedArchitectures {
					if sa == ec2types.ArchitectureTypeX8664 {
						hasX86 = true
						break
					}
				}
				if !hasX86 {
					arch = string(it.ProcessorInfo.SupportedArchitectures[0])
				}
			}
			fam := name
			if idx := strings.IndexByte(name, '.'); idx > 0 {
				fam = name[:idx]
			}
			vendor := "intel"
			if strings.HasSuffix(fam, "a") || strings.Contains(fam, "a") {
				vendor = "amd"
			}
			ebsBW := 10000
			if it.EbsInfo != nil && it.EbsInfo.EbsOptimizedInfo != nil && it.EbsInfo.EbsOptimizedInfo.MaximumBandwidthInMbps != nil {
				ebsBW = int(*it.EbsInfo.EbsOptimizedInfo.MaximumBandwidthInMbps)
			}
			zs := zonesByType[name]
			sort.Strings(zs)
			result = append(result, provider.MachineType{
				Name:   name,
				Family: fam,
				CPU:    int(*it.VCpuInfo.DefaultVCpus),
				MemMiB: int(*it.MemoryInfo.SizeInMiB),
				Arch:   arch,
				CPUGen: "x86-64-v3",
				Zones:  zs,
				Vendor: vendor,
				Capabilities: provider.MachineCapabilities{
					PremiumIO:        true,
					NVMe:             true,
					MaxDataDisks:     16,
					EBSBandwidthMbps: ebsBW,
				},
			})
		}
	}

	a.mu.Lock()
	a.machines[cacheKey] = result
	a.mu.Unlock()
	return result, nil
}

func preferredAWSFamilyPatterns() []string {
	seen := map[string]bool{}
	var out []string
	for _, ratio := range []int{2, 4, 8} {
		prefs, err := catalog.FamilyPrefs("aws", ratio)
		if err != nil {
			continue
		}
		for _, f := range prefs {
			p := f + ".*"
			if !seen[p] {
				seen[p] = true
				out = append(out, p)
			}
		}
	}
	if len(out) == 0 {
		return []string{"m7i.*", "m7a.*", "m6i.*", "c7i.*", "r7i.*"}
	}
	return out
}
