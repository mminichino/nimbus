// SPDX-License-Identifier: GPL-3.0-only

package live

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/ec2"
	ec2types "github.com/aws/aws-sdk-go-v2/service/ec2/types"

	"github.com/mminichino/nimbus/internal/plan"
	"github.com/mminichino/nimbus/internal/provider"
	"github.com/mminichino/nimbus/internal/spec"
)

type foundationDriver struct{ c *Cloud }

func (f foundationDriver) Create(ctx context.Context, req provider.FoundationCreateRequest) (provider.FoundationResource, error) {
	switch req.Kind {
	case plan.KindContainer:
		return provider.FoundationResource{CloudID: f.c.region, Attrs: map[string]any{"region": f.c.region, "logicalId": req.LogicalID}}, nil
	case plan.KindNetwork:
		return f.createVPC(ctx, req)
	case plan.KindGateway:
		return f.createGateway(ctx, req)
	case plan.KindRoutes:
		return f.createRoutes(ctx, req)
	case plan.KindSubnet:
		return f.createSubnet(ctx, req)
	case plan.KindFWSet, plan.KindFWGroup:
		return f.createSecurityGroup(ctx, req)
	case plan.KindSSHKey:
		return f.importKey(ctx, req)
	default:
		return provider.FoundationResource{}, fmt.Errorf("unsupported foundation kind %s", req.Kind)
	}
}

func (f foundationDriver) Delete(ctx context.Context, cloudID, kind string) error {
	deleteFn := func(ctx context.Context) error {
		switch kind {
		case plan.KindNetwork:
			_, err := f.c.ec2.DeleteVpc(ctx, &ec2.DeleteVpcInput{VpcId: aws.String(cloudID)})
			return ignoreNotFound(err)
		case plan.KindGateway:
			if err := f.detachGateway(ctx, cloudID); err != nil {
				return err
			}
			_, err := f.c.ec2.DeleteInternetGateway(ctx, &ec2.DeleteInternetGatewayInput{InternetGatewayId: aws.String(cloudID)})
			return ignoreNotFound(err)
		case plan.KindSubnet:
			_, err := f.c.ec2.DeleteSubnet(ctx, &ec2.DeleteSubnetInput{SubnetId: aws.String(cloudID)})
			return ignoreNotFound(err)
		case plan.KindFWSet, plan.KindFWGroup:
			_, err := f.c.ec2.DeleteSecurityGroup(ctx, &ec2.DeleteSecurityGroupInput{GroupId: aws.String(cloudID)})
			return ignoreNotFound(err)
		case plan.KindSSHKey:
			_, err := f.c.ec2.DeleteKeyPair(ctx, &ec2.DeleteKeyPairInput{KeyName: aws.String(cloudID)})
			return ignoreNotFound(err)
		case plan.KindRoutes:
			if err := f.disassociateRouteTable(ctx, cloudID); err != nil {
				return err
			}
			_, err := f.c.ec2.DeleteRouteTable(ctx, &ec2.DeleteRouteTableInput{RouteTableId: aws.String(cloudID)})
			return ignoreNotFound(err)
		default:
			return nil
		}
	}
	return withDependencyRetry(ctx, deleteFn)
}

func (f foundationDriver) detachGateway(ctx context.Context, igwID string) error {
	out, err := f.c.ec2.DescribeInternetGateways(ctx, &ec2.DescribeInternetGatewaysInput{
		InternetGatewayIds: []string{igwID},
	})
	if err != nil {
		return ignoreNotFound(err)
	}
	for _, igw := range out.InternetGateways {
		for _, att := range igw.Attachments {
			if att.VpcId != nil && *att.VpcId != "" {
				if _, err := f.c.ec2.DetachInternetGateway(ctx, &ec2.DetachInternetGatewayInput{
					InternetGatewayId: aws.String(igwID),
					VpcId:             att.VpcId,
				}); err != nil && !isAWSNotFound(err) {
					return err
				}
			}
		}
	}
	return nil
}

func (f foundationDriver) disassociateRouteTable(ctx context.Context, rtID string) error {
	out, err := f.c.ec2.DescribeRouteTables(ctx, &ec2.DescribeRouteTablesInput{
		RouteTableIds: []string{rtID},
	})
	if err != nil {
		return ignoreNotFound(err)
	}
	for _, rt := range out.RouteTables {
		for _, assoc := range rt.Associations {
			if assoc.Main != nil && *assoc.Main {
				continue
			}
			if assoc.RouteTableAssociationId != nil {
				if _, err := f.c.ec2.DisassociateRouteTable(ctx, &ec2.DisassociateRouteTableInput{
					AssociationId: assoc.RouteTableAssociationId,
				}); err != nil && !isAWSNotFound(err) {
					return err
				}
			}
		}
	}
	return nil
}

func (f foundationDriver) Describe(ctx context.Context, cloudID, kind string) (provider.FoundationResource, error) {
	switch kind {
	case plan.KindNetwork:
		out, err := f.c.ec2.DescribeVpcs(ctx, &ec2.DescribeVpcsInput{VpcIds: []string{cloudID}})
		if err != nil {
			return provider.FoundationResource{}, mapAWSError(err)
		}
		if len(out.Vpcs) == 0 {
			return provider.FoundationResource{}, fmt.Errorf("not found")
		}
		v := out.Vpcs[0]
		attrs := map[string]any{"logicalId": cloudID}
		if v.CidrBlock != nil {
			attrs["cidr"] = *v.CidrBlock
		}
		return provider.FoundationResource{CloudID: cloudID, Attrs: attrs}, nil
	case plan.KindSubnet:
		out, err := f.c.ec2.DescribeSubnets(ctx, &ec2.DescribeSubnetsInput{SubnetIds: []string{cloudID}})
		if err != nil {
			return provider.FoundationResource{}, mapAWSError(err)
		}
		if len(out.Subnets) == 0 {
			return provider.FoundationResource{}, fmt.Errorf("not found")
		}
		s := out.Subnets[0]
		attrs := map[string]any{"logicalId": cloudID}
		if s.AvailabilityZone != nil {
			attrs["zone"] = *s.AvailabilityZone
		}
		return provider.FoundationResource{CloudID: cloudID, Attrs: attrs}, nil
	case plan.KindGateway:
		out, err := f.c.ec2.DescribeInternetGateways(ctx, &ec2.DescribeInternetGatewaysInput{InternetGatewayIds: []string{cloudID}})
		if err != nil {
			return provider.FoundationResource{}, mapAWSError(err)
		}
		if len(out.InternetGateways) == 0 {
			return provider.FoundationResource{}, fmt.Errorf("not found")
		}
		return provider.FoundationResource{CloudID: cloudID, Attrs: map[string]any{"logicalId": cloudID}}, nil
	case plan.KindRoutes:
		out, err := f.c.ec2.DescribeRouteTables(ctx, &ec2.DescribeRouteTablesInput{RouteTableIds: []string{cloudID}})
		if err != nil {
			return provider.FoundationResource{}, mapAWSError(err)
		}
		if len(out.RouteTables) == 0 {
			return provider.FoundationResource{}, fmt.Errorf("not found")
		}
		return provider.FoundationResource{CloudID: cloudID, Attrs: map[string]any{"logicalId": cloudID}}, nil
	case plan.KindFWSet, plan.KindFWGroup:
		out, err := f.c.ec2.DescribeSecurityGroups(ctx, &ec2.DescribeSecurityGroupsInput{GroupIds: []string{cloudID}})
		if err != nil {
			return provider.FoundationResource{}, mapAWSError(err)
		}
		if len(out.SecurityGroups) == 0 {
			return provider.FoundationResource{}, fmt.Errorf("not found")
		}
		return provider.FoundationResource{CloudID: cloudID, Attrs: map[string]any{"logicalId": cloudID}}, nil
	case plan.KindSSHKey:
		out, err := f.c.ec2.DescribeKeyPairs(ctx, &ec2.DescribeKeyPairsInput{KeyNames: []string{cloudID}})
		if err != nil {
			return provider.FoundationResource{}, mapAWSError(err)
		}
		if len(out.KeyPairs) == 0 {
			return provider.FoundationResource{}, fmt.Errorf("not found")
		}
		return provider.FoundationResource{CloudID: cloudID, Attrs: map[string]any{"logicalId": cloudID}}, nil
	default:
		return provider.FoundationResource{CloudID: cloudID, Attrs: map[string]any{"logicalId": cloudID}}, nil
	}
}

func (f foundationDriver) createVPC(ctx context.Context, req provider.FoundationCreateRequest) (provider.FoundationResource, error) {
	cidr := fmt.Sprint(req.Attrs["cidr"])
	out, err := f.c.ec2.CreateVpc(ctx, &ec2.CreateVpcInput{
		CidrBlock:         aws.String(cidr),
		TagSpecifications: tagSpecs(ec2types.ResourceTypeVpc, req.Tags),
	})
	if err != nil {
		return provider.FoundationResource{}, mapAWSError(err)
	}
	vpcID := aws.ToString(out.Vpc.VpcId)
	_, err = f.c.ec2.ModifyVpcAttribute(ctx, &ec2.ModifyVpcAttributeInput{
		VpcId: aws.String(vpcID), EnableDnsSupport: &ec2types.AttributeBooleanValue{Value: aws.Bool(true)},
	})
	if err != nil {
		return provider.FoundationResource{}, mapAWSError(err)
	}
	_, err = f.c.ec2.ModifyVpcAttribute(ctx, &ec2.ModifyVpcAttributeInput{
		VpcId: aws.String(vpcID), EnableDnsHostnames: &ec2types.AttributeBooleanValue{Value: aws.Bool(true)},
	})
	if err != nil {
		return provider.FoundationResource{}, mapAWSError(err)
	}
	attrs := map[string]any{"logicalId": req.LogicalID, "cidr": cidr, "vpcId": vpcID}
	return provider.FoundationResource{CloudID: vpcID, Attrs: attrs}, nil
}

func (f foundationDriver) createGateway(ctx context.Context, req provider.FoundationCreateRequest) (provider.FoundationResource, error) {
	vpcID, err := f.c.findVPC(ctx, req.Tags["nimbus-set-id"])
	if err != nil {
		return provider.FoundationResource{}, err
	}
	out, err := f.c.ec2.CreateInternetGateway(ctx, &ec2.CreateInternetGatewayInput{
		TagSpecifications: tagSpecs(ec2types.ResourceTypeInternetGateway, req.Tags),
	})
	if err != nil {
		return provider.FoundationResource{}, mapAWSError(err)
	}
	igw := aws.ToString(out.InternetGateway.InternetGatewayId)
	_, err = f.c.ec2.AttachInternetGateway(ctx, &ec2.AttachInternetGatewayInput{
		InternetGatewayId: aws.String(igw), VpcId: aws.String(vpcID),
	})
	if err != nil {
		return provider.FoundationResource{}, mapAWSError(err)
	}
	return provider.FoundationResource{CloudID: igw, Attrs: map[string]any{"logicalId": req.LogicalID, "vpcId": vpcID}}, nil
}

func (f foundationDriver) createRoutes(ctx context.Context, req provider.FoundationCreateRequest) (provider.FoundationResource, error) {
	setID := req.Tags["nimbus-set-id"]
	vpcID, err := f.c.findVPC(ctx, setID)
	if err != nil {
		return provider.FoundationResource{}, err
	}
	igwOut, err := f.c.ec2.DescribeInternetGateways(ctx, &ec2.DescribeInternetGatewaysInput{
		Filters: []ec2types.Filter{tagFilter("nimbus-set-id", setID)},
	})
	if err != nil {
		return provider.FoundationResource{}, mapAWSError(err)
	}
	if len(igwOut.InternetGateways) == 0 {
		return provider.FoundationResource{}, fmt.Errorf("internet gateway not found")
	}
	igw := aws.ToString(igwOut.InternetGateways[0].InternetGatewayId)
	rtOut, err := f.c.ec2.CreateRouteTable(ctx, &ec2.CreateRouteTableInput{
		VpcId: aws.String(vpcID), TagSpecifications: tagSpecs(ec2types.ResourceTypeRouteTable, req.Tags),
	})
	if err != nil {
		return provider.FoundationResource{}, mapAWSError(err)
	}
	rt := aws.ToString(rtOut.RouteTable.RouteTableId)
	_, err = f.c.ec2.CreateRoute(ctx, &ec2.CreateRouteInput{
		RouteTableId: aws.String(rt), DestinationCidrBlock: aws.String("0.0.0.0/0"), GatewayId: aws.String(igw),
	})
	if err != nil {
		return provider.FoundationResource{}, mapAWSError(err)
	}

	// Associate all set subnets with this route table so instances have public internet egress/ingress.
	subOut, err := f.c.ec2.DescribeSubnets(ctx, &ec2.DescribeSubnetsInput{
		Filters: []ec2types.Filter{tagFilter("nimbus-set-id", setID)},
	})
	if err != nil {
		return provider.FoundationResource{}, mapAWSError(err)
	}
	for _, sub := range subOut.Subnets {
		if sub.SubnetId == nil {
			continue
		}
		if _, err := f.c.ec2.AssociateRouteTable(ctx, &ec2.AssociateRouteTableInput{
			RouteTableId: aws.String(rt),
			SubnetId:     sub.SubnetId,
		}); err != nil {
			return provider.FoundationResource{}, mapAWSError(err)
		}
	}

	return provider.FoundationResource{CloudID: rt, Attrs: map[string]any{"logicalId": req.LogicalID}}, nil
}

func (f foundationDriver) createSubnet(ctx context.Context, req provider.FoundationCreateRequest) (provider.FoundationResource, error) {
	vpcID, err := f.c.findVPC(ctx, req.Tags["nimbus-set-id"])
	if err != nil {
		return provider.FoundationResource{}, err
	}
	zone := fmt.Sprint(req.Attrs["zone"])
	cidr := fmt.Sprint(req.Attrs["cidr"])
	out, err := f.c.ec2.CreateSubnet(ctx, &ec2.CreateSubnetInput{
		VpcId: aws.String(vpcID), CidrBlock: aws.String(cidr), AvailabilityZone: aws.String(zone),
		TagSpecifications: tagSpecs(ec2types.ResourceTypeSubnet, req.Tags),
	})
	if err != nil {
		return provider.FoundationResource{}, mapAWSError(err)
	}
	sub := aws.ToString(out.Subnet.SubnetId)
	_, err = f.c.ec2.ModifySubnetAttribute(ctx, &ec2.ModifySubnetAttributeInput{
		SubnetId: aws.String(sub), MapPublicIpOnLaunch: &ec2types.AttributeBooleanValue{Value: aws.Bool(true)},
	})
	if err != nil {
		return provider.FoundationResource{}, mapAWSError(err)
	}
	return provider.FoundationResource{
		CloudID: sub, Attrs: map[string]any{"logicalId": req.LogicalID, "zone": zone, "cidr": cidr},
	}, nil
}

func (f foundationDriver) createSecurityGroup(ctx context.Context, req provider.FoundationCreateRequest) (provider.FoundationResource, error) {
	vpcID, err := f.c.findVPC(ctx, req.Tags["nimbus-set-id"])
	if err != nil {
		return provider.FoundationResource{}, err
	}
	desc := req.CloudName
	out, err := f.c.ec2.CreateSecurityGroup(ctx, &ec2.CreateSecurityGroupInput{
		GroupName: aws.String(req.CloudName), Description: aws.String(desc), VpcId: aws.String(vpcID),
		TagSpecifications: tagSpecs(ec2types.ResourceTypeSecurityGroup, req.Tags),
	})
	if err != nil {
		return provider.FoundationResource{}, mapAWSError(err)
	}
	sg := aws.ToString(out.GroupId)
	if err := f.authorizeRules(ctx, sg, req); err != nil {
		return provider.FoundationResource{}, err
	}
	return provider.FoundationResource{CloudID: sg, Attrs: map[string]any{"logicalId": req.LogicalID}}, nil
}

func (f foundationDriver) authorizeRules(ctx context.Context, sg string, req provider.FoundationCreateRequest) error {
	var perms []ec2types.IpPermission
	vpcCIDR := ""
	if v, ok := req.Attrs["cidr"]; ok && v != nil {
		vpcCIDR = fmt.Sprint(v)
	}
	if req.Kind == plan.KindFWSet {
		for _, cidr := range stringSliceAttr(req.Attrs, "allowCIDRs") {
			perms = append(perms, sshIngress(cidr))
		}
		if vpcCIDR != "" {
			// Allow full intra-VPC traffic between nodes in the resource set.
			perms = append(perms, ec2types.IpPermission{
				IpProtocol: aws.String("-1"),
				IpRanges:   []ec2types.IpRange{{CidrIp: aws.String(vpcCIDR)}},
			})
		}
	}
	if req.Kind == plan.KindFWGroup {
		for _, p := range portsAttr(req.Attrs) {
			perms = append(perms, portIngress(p, vpcCIDR))
		}
	}
	if len(perms) == 0 {
		return nil
	}
	_, err := f.c.ec2.AuthorizeSecurityGroupIngress(ctx, &ec2.AuthorizeSecurityGroupIngressInput{
		GroupId: aws.String(sg), IpPermissions: perms,
	})
	return mapAWSError(err)
}

func stringSliceAttr(attrs map[string]any, key string) []string {
	raw, ok := attrs[key]
	if !ok {
		return nil
	}
	switch v := raw.(type) {
	case []string:
		return v
	case []any:
		var out []string
		for _, x := range v {
			out = append(out, fmt.Sprint(x))
		}
		return out
	default:
		return nil
	}
}

func portsAttr(attrs map[string]any) []spec.Port {
	raw, ok := attrs["ports"]
	if !ok || raw == nil {
		return nil
	}
	if ports, ok := raw.([]spec.Port); ok {
		return ports
	}
	b, err := json.Marshal(raw)
	if err != nil {
		return nil
	}
	var ports []spec.Port
	if err := json.Unmarshal(b, &ports); err != nil {
		return nil
	}
	return ports
}

func sshIngress(cidr string) ec2types.IpPermission {
	from, to := int32(22), int32(22)
	proto := "tcp"
	return ec2types.IpPermission{
		IpProtocol: &proto, FromPort: &from, ToPort: &to,
		IpRanges: []ec2types.IpRange{{CidrIp: aws.String(cidr)}},
	}
}

func portIngress(p spec.Port, vpcCIDR string) ec2types.IpPermission {
	from, to := int32(p.From), int32(p.To)
	if to == 0 {
		to = from
	}
	proto := p.Proto
	if proto == "" {
		proto = "tcp"
	}
	cidr := p.CIDR
	if cidr == "" {
		if p.Source == spec.PortSourceSet && vpcCIDR != "" {
			cidr = vpcCIDR
		} else {
			cidr = "0.0.0.0/0"
		}
	}
	return ec2types.IpPermission{
		IpProtocol: &proto, FromPort: &from, ToPort: &to,
		IpRanges: []ec2types.IpRange{{CidrIp: aws.String(cidr)}},
	}
}

func (f foundationDriver) importKey(ctx context.Context, req provider.FoundationCreateRequest) (provider.FoundationResource, error) {
	pub := fmt.Sprint(req.Attrs["publicKey"])
	name := req.CloudName
	if n := req.Attrs["name"]; n != nil && fmt.Sprint(n) != "" {
		// Scope key name per set to avoid collisions with existing account keypairs.
		name = req.CloudName
	}
	_, err := f.c.ec2.ImportKeyPair(ctx, &ec2.ImportKeyPairInput{
		KeyName: aws.String(name), PublicKeyMaterial: []byte(pub),
		TagSpecifications: tagSpecs(ec2types.ResourceTypeKeyPair, req.Tags),
	})
	if err != nil {
		return provider.FoundationResource{}, mapAWSError(err)
	}
	return provider.FoundationResource{CloudID: name, Attrs: map[string]any{"logicalId": req.LogicalID, "name": name}}, nil
}

func isAWSNotFound(err error) bool {
	if err == nil {
		return false
	}
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, ".notfound") || strings.Contains(msg, "not found")
}

func ignoreNotFound(err error) error {
	if isAWSNotFound(err) {
		return nil
	}
	return err
}
