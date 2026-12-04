// SPDX-License-Identifier: GPL-3.0-only

package live

import (
	"context"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/ec2"
	ec2types "github.com/aws/aws-sdk-go-v2/service/ec2/types"
	"github.com/aws/aws-sdk-go-v2/service/resourcegroupstaggingapi"
	rgtypes "github.com/aws/aws-sdk-go-v2/service/resourcegroupstaggingapi/types"

	"github.com/mminichino/nimbus/internal/plan"
	"github.com/mminichino/nimbus/internal/provider"
)

type inventoryDriver struct{ c *Cloud }

func (i inventoryDriver) FindByTag(ctx context.Context, key, value string) ([]provider.InventoryItem, error) {
	var out []provider.InventoryItem
	paginator := ec2.NewDescribeInstancesPaginator(i.c.ec2, &ec2.DescribeInstancesInput{
		Filters: []ec2types.Filter{{Name: aws.String("tag:" + key), Values: []string{value}}},
	})
	for paginator.HasMorePages() {
		page, err := paginator.NextPage(ctx)
		if err != nil {
			return nil, mapAWSError(err)
		}
		for _, res := range page.Reservations {
			for _, inst := range res.Instances {
				if inst.InstanceId == nil {
					continue
				}
				out = append(out, provider.InventoryItem{
					CloudID: *inst.InstanceId,
					Kind:    plan.KindNode,
					Tags:    instanceTags(inst.Tags),
				})
			}
		}
	}

	volPage := ec2.NewDescribeVolumesPaginator(i.c.ec2, &ec2.DescribeVolumesInput{
		Filters: []ec2types.Filter{{Name: aws.String("tag:" + key), Values: []string{value}}},
	})
	for volPage.HasMorePages() {
		page, err := volPage.NextPage(ctx)
		if err != nil {
			return nil, mapAWSError(err)
		}
		for _, vol := range page.Volumes {
			if vol.VolumeId == nil {
				continue
			}
			out = append(out, provider.InventoryItem{
				CloudID: *vol.VolumeId,
				Kind:    plan.KindDisk,
				Tags:    instanceTags(vol.Tags),
			})
		}
	}

	// Resource groups tagging API for VPCs and other types.
	rgOut, err := i.c.tagging.GetResources(ctx, &resourcegroupstaggingapi.GetResourcesInput{
		TagFilters: []rgtypes.TagFilter{{Key: aws.String(key), Values: []string{value}}},
	})
	if err == nil {
		for _, r := range rgOut.ResourceTagMappingList {
			if r.ResourceARN == nil {
				continue
			}
			out = append(out, provider.InventoryItem{
				CloudID: aws.ToString(r.ResourceARN),
				Tags:    rgTags(r.Tags),
			})
		}
	}
	return out, nil
}

func instanceTags(ts []ec2types.Tag) map[string]string {
	return tagsToMap(ts)
}

func rgTags(ts []rgtypes.Tag) map[string]string {
	out := map[string]string{}
	for _, t := range ts {
		if t.Key != nil && t.Value != nil {
			out[*t.Key] = *t.Value
		}
	}
	return out
}
