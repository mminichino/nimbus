# Nimbus

General-purpose cloud instance automation for AWS, GCP, and Azure.

Nimbus builds a network foundation, starts instance groups, and prepares each
node with a separate agent binary (`nimbus-agent`) that runs declarative recipes.

> **Status:** early development (pre-v0.1.0). APIs and CLI may change.

## Binaries

| Binary | Role |
|---|---|
| `nimbus` | Operator CLI (macOS, Linux, Windows) |
| `nimbus-agent` | Node init agent (linux/amd64 in v1) |

## Quick start

```bash
# Build
make build

# Show version
./bin/nimbus version

# Configure defaults
./bin/nimbus config set ssh.defaultKey ~/.ssh/id_ed25519
./bin/nimbus config list
```

Full deploy/destroy flows land in later phases. See `docs/` as they grow.

## Development

```bash
make build        # nimbus + nimbus-agent
make test         # unit tests
make test-race    # race detector
make lint         # golangci-lint + SPDX check
make licenses     # dependency license gate
```

## License

GNU General Public License v3.0. See [LICENSE](LICENSE) and [NOTICE](NOTICE).
