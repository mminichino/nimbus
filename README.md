# Nimbus

General-purpose cloud instance automation for AWS, GCP, and Azure.

Nimbus builds a network foundation, starts instance groups, and prepares each
node with a separate agent binary (`nimbus-agent`) that runs declarative recipes.

> **Status:** v0.1.0 pre-release track. CLI, state schema, and recipe formats may change until 1.0.

## Binaries

| Binary | Role |
|---|---|
| `nimbus` | Operator CLI (macOS, Linux, Windows) |
| `nimbus-agent` | Node init agent (linux/amd64 in v1) |

## Install

Download a release artifact from [GitHub Releases](https://github.com/mminichino/nimbus/releases) (checksums and SBOM are attached), or build from source:

```bash
make build
./bin/nimbus version
```

## Quick start

See [docs/quick-start.md](docs/quick-start.md) for fake-provider and AWS examples.

```bash
make build
./bin/nimbus config set ssh.defaultKey ~/.ssh/id_ed25519
./bin/nimbus set create demo -n --cloud fake --region fake-1 ...
```

## Development

```bash
make build        # nimbus + nimbus-agent
make test         # unit tests (no e2e)
make test-race    # race detector
make e2e          # smoke e2e against fake (-tags e2e)
make lint         # golangci-lint + SPDX check
make licenses     # dependency license gate
```

Shell completion: `nimbus completion bash|zsh|fish|powershell`.

## Releases

Tag `v*` on `main` to trigger GoReleaser. See [docs/release.md](docs/release.md).

## License

GNU General Public License v3.0. See [LICENSE](LICENSE) and [NOTICE](NOTICE).