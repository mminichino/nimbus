// SPDX-License-Identifier: GPL-3.0-only

package live

import (
	"context"
	"fmt"

	awscfg "github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/service/ec2"
	ec2types "github.com/aws/aws-sdk-go-v2/service/ec2/types"
	"github.com/aws/aws-sdk-go-v2/service/resourcegroupstaggingapi"

	"github.com/mminichino/nimbus/internal/provider"
	"github.com/mminichino/nimbus/internal/provider/fixture"
)

// Cloud uses the AWS SDK for drivers and fixture catalog until live catalog lands.
type Cloud struct {
	name     string
	region   string
	catalog  *fixture.Cloud
	ec2      *ec2.Client
	tagging  *resourcegroupstaggingapi.Client
	identity provider.Identity
}

// Open constructs a live AWS cloud using default credential chain.
func Open(ctx provider.CloudContext) (*Cloud, error) {
	region := ctx.Region
	if region == "" {
		region = "us-east-1"
	}
	loadOpts := []func(*awscfg.LoadOptions) error{awscfg.WithRegion(region)}
	if ctx.AWSProfile != "" {
		loadOpts = append(loadOpts, awscfg.WithSharedConfigProfile(ctx.AWSProfile))
	}
	cfg, err := awscfg.LoadDefaultConfig(context.Background(), loadOpts...)
	if err != nil {
		return nil, provider.MapAuth("aws", "configure AWS_PROFILE or credentials", err)
	}
	cat, err := fixture.New("aws", ctx)
	if err != nil {
		return nil, err
	}
	ident, err := cat.Auth(context.Background())
	if err != nil {
		return nil, err
	}
	ident.Cloud = "aws"
	return &Cloud{
		name: "aws", region: region, catalog: cat,
		ec2: ec2.NewFromConfig(cfg), tagging: resourcegroupstaggingapi.NewFromConfig(cfg),
		identity: ident,
	}, nil
}

func (c *Cloud) Name() string              { return c.name }
func (c *Cloud) Catalog() provider.Catalog { return c.catalog }
func (c *Cloud) Foundation() provider.FoundationDriver {
	return foundationDriver{c: c}
}
func (c *Cloud) Compute() provider.ComputeDriver { return computeDriver{c: c} }
func (c *Cloud) Inventory() provider.Inventory   { return inventoryDriver{c: c} }

func (c *Cloud) Auth(ctx context.Context) (provider.Identity, error) { return c.identity, nil }

func tagFilter(key, value string) ec2types.Filter {
	k := "tag:" + key
	return ec2types.Filter{Name: &k, Values: []string{value}}
}

func (c *Cloud) findVPC(ctx context.Context, setID string) (string, error) {
	if setID == "" {
		return "", fmt.Errorf("missing nimbus-set-id tag")
	}
	out, err := c.ec2.DescribeVpcs(ctx, &ec2.DescribeVpcsInput{
		Filters: []ec2types.Filter{tagFilter("nimbus-set-id", setID)},
	})
	if err != nil {
		return "", mapAWSError(err)
	}
	for _, v := range out.Vpcs {
		if v.VpcId != nil {
			return *v.VpcId, nil
		}
	}
	return "", fmt.Errorf("vpc not found for set %s", setID)
}
