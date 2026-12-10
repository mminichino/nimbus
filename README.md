<p align="center">
  <img src="docs/assets/nimbus-logo.jpg" alt="Nimbus Logo" width="480" />
</p>

# Nimbus

General-purpose cloud instance automation for AWS, GCP, and Azure.

Nimbus builds a network foundation, starts instance groups, and prepares each
node with a separate agent binary (`nimbus-agent`) that runs declarative recipes.

> **Status:** v0.2.0 pre-release track. CLI, state schema, and recipe formats may change until 1.0.

## Features

- **Resource sets**: one cloud, one region, a VPC/VNet, and one or more instance groups, described by a single spec, with `--allow-self` / `allowCIDRs: [self]` operator IP detection and cloud-specific tag validation.
- **Plan / deploy / destroy**: preview changes with `plan`, validate cloud quotas pre-flight (`--skip-preflight` to override), apply with `deploy` and real-time streaming progress (`--no-progress` to silence), and tear everything down cleanly with `destroy`.
- **Local state**: an embedded store with write-ahead resource records, leases, and an operation log. `refresh` reconciles it with cloud inventory, and `state` exports and imports it.
- **Catalog**: query regions, images, shapes, and storage plans in a cloud-neutral way (`nimbus catalog`).
- **Node init**: profiles made of `v1alpha2` recipes are applied over SSH by `nimbus-agent` (native `disk` & `mount`, `pathPrepend`, `facts.env`, time sync, THP, snap/apt/dnf packages, and more). You can add custom recipes and profiles.
- **Providers**: live AWS (`NIMBUS_AWS_LIVE=1`), GCP (`NIMBUS_GCP_LIVE=1`), Azure (`NIMBUS_AZURE_LIVE=1`), and a `fake` provider for local development and CI. Live provider conformance tests require explicit `NIMBUS_LIVE_CONFORMANCE=1` opt-in.
- **Scriptable output**: `-o table|json|yaml` on every command (progress always writes to `stderr`), with documented [exit codes](docs/exit-codes.md).

## Binaries

| Binary | Role |
|---|---|
| `nimbus` | Operator CLI (macOS, Linux, Windows) |
| `nimbus-agent` | Node init agent (linux/amd64 in v1) |

## Install

Download a release artifact from [GitHub Releases](https://github.com/mminichino/nimbus/releases) (checksums and SBOM are attached), or build from source (Go 1.27+):

```bash
make build
export PATH="$PWD/bin:$PATH"
nimbus version
```

Shell completion: `nimbus completion bash|zsh|fish|powershell`.

## Quick start

This runs end to end against the `fake` provider, so no cloud account is needed:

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

See [docs/quick-start.md](docs/quick-start.md) for live AWS, GCP, and Azure usage and more detail.

## Commands

| Command | Purpose |
|---|---|
| `set` | Create, edit, list, and delete resource set specs |
| `plan` | Show planned changes (dry run) |
| `deploy` | Apply changes to match the spec |
| `destroy` | Destroy all resources in a set |
| `refresh` | Reconcile recorded state with cloud inventory |
| `status` / `nodes` | Show set phase, resource counts, and nodes |
| `init` | Initialize nodes with profile recipes over SSH, then run set actions |
| `action` | Run and inspect `DeployAction` workflows on a resource set |
| `profile` / `recipe` | Manage node profiles and recipes (`validate`, `render`, `list`, `import`) |
| `source` | Register, update, and validate Git/local recipe sources |
| `secret` | Manage Nimbus-encrypted secrets (`set`, `generate`, `rotate`, `list`, `show`) |
| `catalog` | Query regions, images, shapes, and storage plans |
| `config` / `state` | Global configuration, and state export/import |
| `whoami` | Show the authenticated cloud identity |
| `version` | Print CLI and bundled agent versions |

Run `nimbus <command> --help` for flags and examples.

## Documentation

- [Quick start](docs/quick-start.md)
- [Recipes (`v1alpha2`)](docs/recipes.md)
- [Deploy actions](docs/actions.md)
- [Recipe sources](docs/sources.md)
- [Secrets](docs/secrets.md)
- [Cloud permissions](docs/permissions.md)
- [Exit codes](docs/exit-codes.md)
- [Releases](docs/release.md)

## Development

```bash
make build        # nimbus + nimbus-agent
make test         # unit tests (no e2e)
make test-race    # race detector
make e2e          # smoke e2e against fake (-tags e2e)
make lint         # golangci-lint + SPDX check
make licenses     # dependency license gate
```

Every `.go` file needs the `// SPDX-License-Identifier: GPL-3.0-only` header (checked by `make lint`).
Work happens on `mm--*` branches and lands through pull requests; nothing is pushed directly to `main`.
See [CONTRIBUTING.md](CONTRIBUTING.md), [AGENTS.md](AGENTS.md), [SECURITY.md](SECURITY.md), and the [Code of Conduct](CODE_OF_CONDUCT.md).

## Releases

Bump `VERSION` and merge to `main` (or push a `v*` tag) to automatically tag and publish a GitHub Release via GoReleaser. See [docs/release.md](docs/release.md).

## License

GNU General Public License v3.0 only. See [LICENSE](LICENSE) and [NOTICE](NOTICE).
