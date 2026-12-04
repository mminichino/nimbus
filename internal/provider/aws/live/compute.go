// SPDX-License-Identifier: GPL-3.0-only

package live

import (
	"context"
	"fmt"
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
	var sgIDs []string
	for _, sg := range sgOut.SecurityGroups {
		if sg.GroupId != nil {
			sgIDs = append(sgIDs, *sg.GroupId)
		}
	}

	image := fmt.Sprint(req.Attrs["imageId"])
	mtype := fmt.Sprint(req.Attrs["machineType"])
	keyName, err := d.findSSHKeyName(ctx, setID)
	if err != nil {
		return provider.ComputeResource{}, err
	}
	token := req.LogicalID
	if len(token) > 64 {
		token = token[:64]
	}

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
		BlockDeviceMappings: defaultBlockDevices(),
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

func defaultBlockDevices() []ec2types.BlockDeviceMapping {
	return []ec2types.BlockDeviceMapping{{
		DeviceName: aws.String("/dev/xvda"),
		Ebs: &ec2types.EbsBlockDevice{
			VolumeSize:          aws.Int32(32),
			VolumeType:          ec2types.VolumeTypeGp3,
			DeleteOnTermination: aws.Bool(true),
		},
	}}
}

func (d computeDriver) Delete(ctx context.Context, cloudID string) error {
	return withDependencyRetry(ctx, func(ctx context.Context) error {
		_, err := d.c.ec2.TerminateInstances(ctx, &ec2.TerminateInstancesInput{
			InstanceIds: []string{cloudID},
		})
		return err
	})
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
	res := provider.ComputeResource{CloudID: cloudID, Attrs: map[string]any{"logicalId": cloudID}}
	if inst.PrivateIpAddress != nil {
		res.PrivateIP = *inst.PrivateIpAddress
	}
	for _, ni := range inst.NetworkInterfaces {
		for _, pip := range ni.PrivateIpAddresses {
			if pip.Association != nil && pip.Association.PublicIp != nil {
				res.PublicIP = *pip.Association.PublicIp
				break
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
