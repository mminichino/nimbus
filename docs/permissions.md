# Cloud permissions (stub)

Nimbus uses your cloud credentials; it does not store secrets. Least-privilege IAM for live operation is documented here as the drivers mature. This stub lists the **AWS** surface area expected for foundation + instance lifecycle (v0.1.0).

## AWS (illustrative)

Attach a policy scoped to regions and resource tags you use (`managed-by=nimbus`, `nimbus-set-id`, etc.). Actions commonly required:

| Area | Example actions |
|------|-----------------|
| VPC / networking | `ec2:CreateVpc`, `ec2:DeleteVpc`, `ec2:CreateSubnet`, `ec2:DeleteSubnet`, `ec2:CreateInternetGateway`, `ec2:AttachInternetGateway`, `ec2:CreateRouteTable`, `ec2:AssociateRouteTable`, `ec2:Describe*` |
| Security | `ec2:CreateSecurityGroup`, `ec2:AuthorizeSecurityGroupIngress`, `ec2:RevokeSecurityGroupIngress`, `ec2:DeleteSecurityGroup` |
| Compute | `ec2:RunInstances`, `ec2:TerminateInstances`, `ec2:StartInstances`, `ec2:StopInstances`, `ec2:DescribeInstances`, `ec2:CreateTags`, `ec2:DeleteTags` |
| Storage | `ec2:CreateVolume`, `ec2:DeleteVolume`, `ec2:AttachVolume`, `ec2:DetachVolume` |
| Keys | `ec2:ImportKeyPair`, `ec2:DeleteKeyPair` |
| Inventory / refresh | `ec2:Describe*`, `tag:GetResources` (Resource Groups Tagging API) |
| Images | `ec2:DescribeImages`, `ssm:GetParametersByPath`, `ssm:GetParameter` (public AMI paths) |
| Pre-flight quotas (optional) | `servicequotas:GetServiceQuota`, `ec2:DescribeVpcs`, `ec2:DescribeInstances` (degrades gracefully if forbidden) |

## GCP / Azure

GCP needs Compute Engine permissions for VPC networks, subnetworks, firewall rules, instances, disks, and read-only `compute.regions.get` / `compute.projects.get` (used for pre-flight quota checks) in a **pre-existing project**. Azure needs Network Contributor + Virtual Machine Contributor on a subscription/resource group, plus read access to `Microsoft.Compute/locations/usages` and `Microsoft.Network/locations/usages` for pre-flight quota checks.

Detailed JSON policies and OIDC federation for CI will be added when the full E2E matrix (Phase 8.2) lands.