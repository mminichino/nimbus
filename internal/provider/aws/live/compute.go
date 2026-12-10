// SPDX-License-Identifier: GPL-3.0-only

package live

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/ec2"
	ec2types "github.com/aws/aws-sdk-go-v2/service/ec2/types"
	"github.com/mminichino/nimbus/internal/provider"
)

type computeDriver struct{ c *Cloud }

func (d computeDriver) Create(ctx context.Context, req provider.ComputeCreateRequest) (provider.ComputeResource, error) {
	setID := req.Tags["nimbus-set-id"]
	subOut, err := d.c.ec2.DescribeSubnets(ctx, &ec2.DescribeSubnetsInput{
		Filters: []ec2types.Filter{
			tagFilter("nimbus-set-id", setID),
			{Name: aws.String("availability-zone"), Values: []string{req.Zone}},
		},
	})
	if err != nil {
		return provider.ComputeResource{}, mapAWSError(err)
	}
	if len(subOut.Subnets) == 0 {
		return provider.ComputeResource{}, fmt.Errorf("subnet not found in %s", req.Zone)
	}
	subnet := aws.ToString(subOut.Subnets[0].SubnetId)

	sgOut, err := d.c.ec2.DescribeSecurityGroups(ctx, &ec2.DescribeSecurityGroupsInput{
		Filters: []ec2types.Filter{tagFilter("nimbus-set-id", setID)},
	})
	if err != nil {
		return provider.ComputeResource{}, mapAWSError(err)
	}
	groupName := fmt.Sprint(req.Attrs["group"])
	var sgIDs []string
	for _, sg := range sgOut.SecurityGroups {
		if sg.GroupId == nil {
			continue
		}
		sgTags := tagsToMap(sg.Tags)
		sgGroup := sgTags["nimbus-group"]
		if sgGroup == "" || sgGroup == groupName {
			sgIDs = append(sgIDs, *sg.GroupId)
		}
	}

	image := fmt.Sprint(req.Attrs["imageId"])
	mtype := fmt.Sprint(req.Attrs["machineType"])
	keyName, err := d.findSSHKeyName(ctx, setID)
	if err != nil {
		return provider.ComputeResource{}, err
	}
	rootDev := d.imageRootDevice(ctx, image)
	bdm := buildBlockDevices(rootDev, req.Attrs)

	token := buildClientToken(req)

	runIn := &ec2.RunInstancesInput{
		ImageId:          aws.String(image),
		InstanceType:     ec2types.InstanceType(mtype),
		MinCount:         aws.Int32(1),
		MaxCount:         aws.Int32(1),
		KeyName:          aws.String(keyName),
		ClientToken:      aws.String(token),
		SubnetId:         aws.String(subnet),
		SecurityGroupIds: sgIDs,
		MetadataOptions: &ec2types.InstanceMetadataOptionsRequest{
			HttpTokens: ec2types.HttpTokensStateRequired,
		},
		TagSpecifications: append(
			tagSpecs(ec2types.ResourceTypeInstance, req.Tags),
			tagSpecs(ec2types.ResourceTypeVolume, req.Tags)...,
		),
		BlockDeviceMappings: bdm,
	}
	out, err := d.c.ec2.RunInstances(ctx, runIn)
	if err != nil {
		return provider.ComputeResource{}, mapAWSError(err)
	}
	if len(out.Instances) == 0 || out.Instances[0].InstanceId == nil {
		return provider.ComputeResource{}, fmt.Errorf("no instance returned")
	}
	instID := aws.ToString(out.Instances[0].InstanceId)

	w := ec2.NewInstanceRunningWaiter(d.c.ec2)
	if err := w.Wait(ctx, &ec2.DescribeInstancesInput{InstanceIds: []string{instID}}, 5*time.Minute); err != nil {
		return provider.ComputeResource{}, mapAWSError(err)
	}
	obs, err := d.Describe(ctx, instID)
	if err != nil {
		return provider.ComputeResource{}, err
	}
	deadline := time.Now().Add(2 * time.Minute)
	for obs.PublicIP == "" && time.Now().Before(deadline) {
		time.Sleep(2 * time.Second)
		obs, err = d.Describe(ctx, instID)
		if err != nil {
			return provider.ComputeResource{}, err
		}
	}
	attrs := cloneMap(req.Attrs)
	attrs["logicalId"] = req.LogicalID
	obs.Attrs = attrs
	return obs, nil
}

func (d computeDriver) imageRootDevice(ctx context.Context, imageID string) string {
	out, err := d.c.ec2.DescribeImages(ctx, &ec2.DescribeImagesInput{ImageIds: []string{imageID}})
	if err == nil && len(out.Images) > 0 && out.Images[0].RootDeviceName != nil && *out.Images[0].RootDeviceName != "" {
		return *out.Images[0].RootDeviceName
	}
	return "/dev/sda1"
}

func buildBlockDevices(rootDev string, attrs map[string]any) []ec2types.BlockDeviceMapping {
	rootGiB := intAttr(attrs, "rootGiB", 64)
	rootType := ec2types.VolumeTypeGp3
	if t := strAttr(attrs, "rootDiskType"); t != "" {
		rootType = ec2types.VolumeType(t)
	}
	rootEBS := &ec2types.EbsBlockDevice{
		VolumeSize:          aws.Int32(int32(rootGiB)),
		VolumeType:          rootType,
		DeleteOnTermination: aws.Bool(true),
	}
	bdm := []ec2types.BlockDeviceMapping{{
		DeviceName: aws.String(rootDev),
		Ebs:        rootEBS,
	}}

	dataCount := intAttr(attrs, "dataDiskCount", 0)
	dataSize := intAttr(attrs, "dataDiskSizeGiB", 0)
	dataIOPS := intAttr(attrs, "dataDiskIOPS", 0)
	dataTP := intAttr(attrs, "dataDiskThroughput", 0)
	dataType := ec2types.VolumeTypeGp3
	if t := strAttr(attrs, "dataDiskType"); t != "" {
		dataType = ec2types.VolumeType(t)
	}
	for i := 0; i < dataCount && dataSize > 0; i++ {
		devLetter := byte('b' + i)
		ebs := &ec2types.EbsBlockDevice{
			VolumeSize:          aws.Int32(int32(dataSize)),
			VolumeType:          dataType,
			DeleteOnTermination: aws.Bool(true),
		}
		if dataType == ec2types.VolumeTypeGp3 {
			if dataIOPS >= 3000 {
				ebs.Iops = aws.Int32(int32(dataIOPS))
			}
			if dataTP >= 125 {
				ebs.Throughput = aws.Int32(int32(dataTP))
			}
		}
		bdm = append(bdm, ec2types.BlockDeviceMapping{
			DeviceName: aws.String(fmt.Sprintf("/dev/sd%c", devLetter)),
			Ebs:        ebs,
		})
	}
	return bdm
}

func (d computeDriver) Delete(ctx context.Context, cloudID string) error {
	err := withDependencyRetry(ctx, func(ctx context.Context) error {
		_, err := d.c.ec2.TerminateInstances(ctx, &ec2.TerminateInstancesInput{
			InstanceIds: []string{cloudID},
		})
		return ignoreNotFound(err)
	})
	if err != nil {
		return err
	}
	w := ec2.NewInstanceTerminatedWaiter(d.c.ec2)
	if err := w.Wait(ctx, &ec2.DescribeInstancesInput{InstanceIds: []string{cloudID}}, 5*time.Minute); err != nil {
		if isAWSNotFound(err) {
			return nil
		}
		return mapAWSError(err)
	}
	return nil
}

func (d computeDriver) Describe(ctx context.Context, cloudID string) (provider.ComputeResource, error) {
	out, err := d.c.ec2.DescribeInstances(ctx, &ec2.DescribeInstancesInput{InstanceIds: []string{cloudID}})
	if err != nil {
		return provider.ComputeResource{}, mapAWSError(err)
	}
	if len(out.Reservations) == 0 || len(out.Reservations[0].Instances) == 0 {
		return provider.ComputeResource{}, fmt.Errorf("not found")
	}
	inst := out.Reservations[0].Instances[0]
	if inst.State != nil && (inst.State.Name == ec2types.InstanceStateNameTerminated || inst.State.Name == ec2types.InstanceStateNameShuttingDown) {
		return provider.ComputeResource{}, fmt.Errorf("instance %s is %s", cloudID, inst.State.Name)
	}
	res := provider.ComputeResource{CloudID: cloudID, Attrs: map[string]any{"logicalId": cloudID}}
	if inst.PrivateIpAddress != nil {
		res.PrivateIP = *inst.PrivateIpAddress
	}
	if inst.PublicIpAddress != nil {
		res.PublicIP = *inst.PublicIpAddress
	}
	if res.PublicIP == "" {
		for _, ni := range inst.NetworkInterfaces {
			for _, pip := range ni.PrivateIpAddresses {
				if pip.Association != nil && pip.Association.PublicIp != nil {
					res.PublicIP = *pip.Association.PublicIp
					break
				}
			}
		}
	}
	return res, nil
}

func (d computeDriver) Start(ctx context.Context, cloudID string) error {
	_, err := d.c.ec2.StartInstances(ctx, &ec2.StartInstancesInput{InstanceIds: []string{cloudID}})
	return mapAWSError(err)
}

func (d computeDriver) Stop(ctx context.Context, cloudID string) error {
	_, err := d.c.ec2.StopInstances(ctx, &ec2.StopInstancesInput{InstanceIds: []string{cloudID}})
	return mapAWSError(err)
}

func (d computeDriver) findSSHKeyName(ctx context.Context, setID string) (string, error) {
	out, err := d.c.ec2.DescribeKeyPairs(ctx, &ec2.DescribeKeyPairsInput{
		Filters: []ec2types.Filter{tagFilter("nimbus-set-id", setID)},
	})
	if err != nil {
		return "", mapAWSError(err)
	}
	if len(out.KeyPairs) == 0 {
		return "", fmt.Errorf("ssh key not found for set %s", setID)
	}
	if out.KeyPairs[0].KeyName != nil {
		return *out.KeyPairs[0].KeyName, nil
	}
	return "", fmt.Errorf("ssh key missing name")
}

func cloneMap(m map[string]any) map[string]any {
	out := make(map[string]any, len(m))
	for k, v := range m {
		out[k] = v
	}
	return out
}

func intAttr(m map[string]any, key string, def int) int {
	v, ok := m[key]
	if !ok || v == nil {
		return def
	}
	switch n := v.(type) {
	case int:
		return n
	case int64:
		return int(n)
	case float64:
		return int(n)
	case string:
		if parsed, err := strconv.Atoi(n); err == nil {
			return parsed
		}
	}
	return def
}

func strAttr(m map[string]any, key string) string {
	v, ok := m[key]
	if !ok || v == nil {
		return ""
	}
	return fmt.Sprint(v)
}

// buildClientToken builds an EC2 RunInstances ClientToken (<=64 ASCII chars) scoped to the
// create attempt so SDK retries stay idempotent while re-deploys or replacements within 24h never collide.
func buildClientToken(req provider.ComputeCreateRequest) string {
	tok := strings.TrimSpace(req.IdempotencyToken)
	if tok == "" {
		var b [16]byte
		_, _ = rand.Read(b[:])
		tok = hex.EncodeToString(b[:])
	}
	setID := strings.TrimSpace(req.Tags["nimbus-set-id"])
	var raw string
	if setID != "" {
		raw = setID + "-" + tok
	} else {
		raw = "nb-" + tok
	}
	if len(raw) > 64 {
		raw = raw[:64]
	}
	return raw
}
