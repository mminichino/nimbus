// SPDX-License-Identifier: GPL-3.0-only

package live

import (
	"context"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/ec2"
	ec2types "github.com/aws/aws-sdk-go-v2/service/ec2/types"

	"github.com/mminichino/nimbus/internal/plan"
	"github.com/mminichino/nimbus/internal/provider"
)

type inventoryDriver struct{ c *Cloud }

func (i inventoryDriver) FindByTag(ctx context.Context, key, value string) ([]provider.InventoryItem, error) {
	filter := ec2types.Filter{Name: aws.String("tag:" + key), Values: []string{value}}
	var out []provider.InventoryItem

	paginator := ec2.NewDescribeInstancesPaginator(i.c.ec2, &ec2.DescribeInstancesInput{
		Filters: []ec2types.Filter{filter},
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
				if inst.State != nil && inst.State.Name == ec2types.InstanceStateNameTerminated {
					continue
				}
				out = append(out, provider.InventoryItem{
					CloudID: *inst.InstanceId,
					Kind:    plan.KindNode,
					Tags:    tagsToMap(inst.Tags),
				})
			}
		}
	}

	if vpcs, err := i.c.ec2.DescribeVpcs(ctx, &ec2.DescribeVpcsInput{Filters: []ec2types.Filter{filter}}); err == nil {
		for _, v := range vpcs.Vpcs {
			if v.VpcId != nil {
				out = append(out, provider.InventoryItem{CloudID: *v.VpcId, Kind: plan.KindNetwork, Tags: tagsToMap(v.Tags)})
			}
		}
	}
	if subs, err := i.c.ec2.DescribeSubnets(ctx, &ec2.DescribeSubnetsInput{Filters: []ec2types.Filter{filter}}); err == nil {
		for _, s := range subs.Subnets {
			if s.SubnetId != nil {
				out = append(out, provider.InventoryItem{CloudID: *s.SubnetId, Kind: plan.KindSubnet, Tags: tagsToMap(s.Tags)})
			}
		}
	}
	if igws, err := i.c.ec2.DescribeInternetGateways(ctx, &ec2.DescribeInternetGatewaysInput{Filters: []ec2types.Filter{filter}}); err == nil {
		for _, g := range igws.InternetGateways {
			if g.InternetGatewayId != nil {
				out = append(out, provider.InventoryItem{CloudID: *g.InternetGatewayId, Kind: plan.KindGateway, Tags: tagsToMap(g.Tags)})
			}
		}
	}
	if rts, err := i.c.ec2.DescribeRouteTables(ctx, &ec2.DescribeRouteTablesInput{Filters: []ec2types.Filter{filter}}); err == nil {
		for _, r := range rts.RouteTables {
			if r.RouteTableId != nil {
				out = append(out, provider.InventoryItem{CloudID: *r.RouteTableId, Kind: plan.KindRoutes, Tags: tagsToMap(r.Tags)})
			}
		}
	}
	if sgs, err := i.c.ec2.DescribeSecurityGroups(ctx, &ec2.DescribeSecurityGroupsInput{Filters: []ec2types.Filter{filter}}); err == nil {
		for _, s := range sgs.SecurityGroups {
			if s.GroupId != nil {
				kind := plan.KindFWSet
				t := tagsToMap(s.Tags)
				if t["nimbus-group"] != "" {
					kind = plan.KindFWGroup
				}
				out = append(out, provider.InventoryItem{CloudID: *s.GroupId, Kind: kind, Tags: t})
			}
		}
	}
	if kps, err := i.c.ec2.DescribeKeyPairs(ctx, &ec2.DescribeKeyPairsInput{Filters: []ec2types.Filter{filter}}); err == nil {
		for _, k := range kps.KeyPairs {
			if k.KeyName != nil {
				out = append(out, provider.InventoryItem{CloudID: *k.KeyName, Kind: plan.KindSSHKey, Tags: tagsToMap(k.Tags)})
			}
		}
	}
	return out, nil
}
