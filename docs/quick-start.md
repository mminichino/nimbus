# Quick start

Nimbus provisions a **resource set**: one cloud, one region, a VPC/VNet, and one or more instance groups. This guide covers local development with the **fake** provider and live AWS, GCP, and Azure deployments.

## Prerequisites

- Go 1.27+ (see `go.mod`)
- An SSH key pair (`ssh-keygen -t ed25519`)
- For live clouds: credentials via the usual SDK chain (AWS profile/SSO, `gcloud auth application-default login`, `az login`)

## Build

```bash
make build
export PATH="$PWD/bin:$PATH"
nimbus version
```

## Fake provider (no cloud account)

The `fake` cloud exercises provisioning, state, and inventory locally.

```bash
export NIMBUS_STATE_DIR="$PWD/.nimbus-state"
export NIMBUS_FAKE_STORE="$PWD/.nimbus-fake-cloud.json"

nimbus set create demo -n \
  --cloud fake --region fake-1 --cidr 10.10.0.0/16 \
  --ssh-key ~/.ssh/id_ed25519 \
  --allow-cidr 203.0.113.0/24 \
  --group name=app,count=1,az=fake-1a,os=ubuntu-24.04,shape=4x16 \
  --profile none

nimbus plan demo
nimbus deploy demo --auto-approve --skip-init
nimbus status demo
nimbus destroy demo --auto-approve
nimbus set delete demo
```

`NIMBUS_FAKE_STORE` persists the in-memory fake cloud between CLI invocations (required for multi-step workflows).

## AWS (live)

```bash
export NIMBUS_AWS_LIVE=1
export AWS_PROFILE=your-profile   # or instance role / SSO

nimbus set create demo -n \
  --cloud aws --region us-east-2 --cidr 10.11.0.0/16 \
  --ssh-key ~/.ssh/id_ed25519 \
  --allow-self \
  --group name=app,count=1,az=us-east-2a,os=ubuntu-24.04,shape=4x16 \
  --profile base

nimbus deploy demo --auto-approve
nimbus destroy demo --auto-approve
nimbus set delete demo
```

You can also use `allowCIDRs: [self]` or `cidr: self` inside a YAML spec file passed to `nimbus set create -f set.yaml`; Nimbus detects your current public IP via agreeing echo services and persists the concrete `<ip>/32` (or `<ip>/128`) CIDR.

During `nimbus deploy`, Nimbus runs pre-flight cloud quota checks against your planned deltas (use `--skip-preflight` to override) and streams real-time progress for cloud resources, node initialization, and deploy actions to `stderr` (use `--no-progress` to disable).

## GCP (live)

```bash
export NIMBUS_GCP_LIVE=1
export GOOGLE_CLOUD_PROJECT=your-gcp-project   # or set via gcloud config / --project

nimbus set create demo -n \
  --cloud gcp --region us-central1 --cidr 10.12.0.0/16 \
  --ssh-key ~/.ssh/id_ed25519 \
  --allow-self \
  --group name=app,count=1,az=us-central1-a,os=ubuntu-24.04,shape=4x16 \
  --profile base

nimbus deploy demo --auto-approve
nimbus destroy demo --auto-approve
nimbus set delete demo
```

Authentication uses `GOOGLE_OAUTH_ACCESS_TOKEN`, `gcloud auth application-default print-access-token`, or `gcloud auth print-access-token`.

## Azure (live)

```bash
export NIMBUS_AZURE_LIVE=1
export AZURE_SUBSCRIPTION_ID=your-subscription-id   # or active az CLI subscription

nimbus set create demo -n \
  --cloud azure --region westus2 --cidr 10.13.0.0/16 \
  --ssh-key ~/.ssh/id_ed25519 \
  --allow-self \
  --group name=app,count=1,az=1,os=ubuntu-24.04,shape=4x16 \
  --profile base

nimbus deploy demo --auto-approve
nimbus destroy demo --auto-approve
nimbus set delete demo
```

Authentication uses `AZURE_ACCESS_TOKEN` or `az account get-access-token`.

## Live provider conformance tests

Running `go test ./...` stays 100% offline even when `NIMBUS_AWS_LIVE=1`, `NIMBUS_GCP_LIVE=1`, or `NIMBUS_AZURE_LIVE=1` is exported in your shell. To intentionally run live provider conformance tests that create and clean up real cloud resources, explicitly set `NIMBUS_LIVE_CONFORMANCE=1`:

```bash
NIMBUS_LIVE_CONFORMANCE=1 NIMBUS_AWS_LIVE=1 go test -v ./internal/provider/aws/live/...
```

## E2E smoke tests

```bash
make e2e          # fake smoke (builds bin/nimbus if needed)
# optional live AWS:
NIMBUS_E2E_AWS=1 NIMBUS_AWS_LIVE=1 make e2e
```

Default `go test ./...` does not run e2e (build tag `e2e`).

## Shell completion

```bash
nimbus completion bash > ~/.local/share/bash-completion/completions/nimbus
# zsh/fish/powershell: see nimbus completion --help
```