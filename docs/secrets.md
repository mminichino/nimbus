# Secrets

Recipes and actions declare required secrets in `spec.secrets`; resource sets bind them in `secrets:`. Values are resolved at run time on the control plane and delivered to nodes in `secrets.json` (mode `0600`) next to `bundle.json`, then deleted immediately after the run.

## Supported Backends

| Backend | Set Binding | Notes |
| --- | --- | --- |
| AWS Secrets Manager | `aws: {secretId, key?, versionStage?, region?, profile?}` | Uses set AWS profile/region by default; `key` extracts one JSON field |
| GCP Secret Manager | `gcp: {project?, name, version?, key?}` | Defaults `project` to set's `gcpProject` and `version` to `latest` |
| Azure Key Vault | `azure: {vault, name, version?, key?}` | Uses Azure CLI / `AZURE_KEYVAULT_TOKEN` |
| Nimbus-managed | `nimbus: <name>` | AES-256-GCM encrypted in state store |
| Auto-generated | `generate: {length, charset}` in declaration | Creates `<set>/<owner>/<secret>` in Nimbus store on first use when unbound |

## Master Key Resolution (Nimbus-Managed Secrets)

1. `NIMBUS_MASTER_KEY` environment variable (recommended for CI)
2. OS keychain (macOS Keychain)
3. `~/.nimbus/keys/master.key` (mode `0600`, auto-created on first use)

## Security & Handling Rules

- `bundle.json` contains only secret names, never values.
- Bundle and action input hashes include `SHA-256(value)`, so secret rotation triggers a rerun without leaking values into state.
- All resolved values are registered with `internal/log` redaction and masked from logs, events, and reports.
- Pass secrets via `env` rather than directly in `command`/`argv`/`script` (`nimbus recipe validate` warns otherwise).
- Unreachable cloud backends fail before any node is touched.

## CLI

```sh
nimbus secret set db-admin [--set shop] [--from-file path | --stdin]
nimbus secret generate db-admin --length 24 --charset alnum [--set shop]
nimbus secret list [--set shop]
nimbus secret show db-admin --reveal [--set shop]
nimbus secret rotate db-admin [--set shop]
nimbus secret delete db-admin [--set shop]
```
