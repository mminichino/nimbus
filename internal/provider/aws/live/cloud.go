// SPDX-License-Identifier: GPL-3.0-only

package live

import (
	"context"
	"fmt"

	"github.com/aws/aws-sdk-go-v2/aws"
	awscfg "github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/service/ec2"
	ec2types "github.com/aws/aws-sdk-go-v2/service/ec2/types"
	"github.com/aws/aws-sdk-go-v2/service/resourcegroupstaggingapi"
	"github.com/aws/aws-sdk-go-v2/service/sts"

	"github.com/mminichino/nimbus/internal/provider"
)

// Cloud uses live AWS SDK v2 clients for catalog, foundation, compute, and inventory.
type Cloud struct {
	name    string
	region  string
	awsCfg  aws.Config
	ec2     *ec2.Client
	sts     *sts.Client
	tagging *resourcegroupstaggingapi.Client
	catalog *awsCatalog
}

// Open constructs a live AWS cloud using the default credential chain.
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
	c := &Cloud{
		name:    "aws",
		region:  region,
		awsCfg:  cfg,
		ec2:     ec2.NewFromConfig(cfg),
		sts:     sts.NewFromConfig(cfg),
		tagging: resourcegroupstaggingapi.NewFromConfig(cfg),
	}
	c.catalog = newAWSCatalog(c)
	return c, nil
}

func (c *Cloud) ec2ForRegion(region string) *ec2.Client {
	if region == "" || region == c.region {
		return c.ec2
	}
	cfg := c.awsCfg.Copy()
	cfg.Region = region
	return ec2.NewFromConfig(cfg)
}

func (c *Cloud) Name() string                          { return c.name }
func (c *Cloud) Catalog() provider.Catalog             { return c.catalog }
func (c *Cloud) Foundation() provider.FoundationDriver { return foundationDriver{c: c} }
func (c *Cloud) Compute() provider.ComputeDriver       { return computeDriver{c: c} }
func (c *Cloud) Inventory() provider.Inventory         { return inventoryDriver{c: c} }

func (c *Cloud) Auth(ctx context.Context) (provider.Identity, error) {
	out, err := c.sts.GetCallerIdentity(ctx, &sts.GetCallerIdentityInput{})
	if err != nil {
		return provider.Identity{}, provider.MapAuth("aws", "configure AWS_PROFILE or credentials", err)
	}
	return provider.Identity{
		Cloud:     "aws",
		Account:   aws.ToString(out.Account),
		Principal: aws.ToString(out.Arn),
	}, nil
}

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
