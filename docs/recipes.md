# Recipes (`nimbus.dev/v1alpha2`)

A `NodeRecipe` declares convergent resources applied to every node of an instance group during `nimbus init`. `v1alpha1` (`kind: Recipe`) recipes continue to load unchanged.

## Structure

```yaml
apiVersion: nimbus.dev/v1alpha2
kind: NodeRecipe
metadata:
  name: my-node-prep
  version: 1.0.0
  description: One-line summary
spec:
  include:
    - base@^0.1
  params:
    dataPath:
      type: string          # string | int | bool | list | map
      default: /data
      pattern: ^/
      description: Mount point for data volumes
  secrets:
    apiToken:
      required: true
  env:
    HOME: /root
  pathPrepend:
    - /opt/myapp/bin
  resources:
    - id: check-os
      type: assert
      with:
        that: eq .facts.os.family "debian"
        message: Requires Debian or Ubuntu, found ${{ .facts.os.id }}
```

## Templating

- **Delimiters:** `${{ ... }}` (trim whitespace with `${{-` and `-}}`). Values need no YAML quoting and shell `$VAR` / `${VAR}` pass through untouched.
- **Bare expression fields:** `when`, `loop`, `on.where`, `primary.where`, `assert.that`, and `retries.until` take bare template pipelines without delimiters.
- **Strict mode:** `missingkey=error`. Errors identify recipe, resource, field, and key. Use `default` or `hasKey` for optional values.
- **Native values:** A scalar containing a single `${{ ... }}` action preserves its native Go type (lists, maps, ints, bools).
- **Flow collections:** Never put `${{ }}` inside `[ ]` or `{ }`; use block style. Checked by `nimbus recipe validate`.
- **Render order:** Fields render before first apply; resources referencing `.results` or `.changed` render just before execution.

### Context Fields

`.node`, `.nodes`, `.groups`, `.set`, `.params`, `.vars`, `.secrets`, `.facts` (including `.facts.env.PATH`, `.facts.blockDevices`, `.facts.disks`, `.facts.mounts`), `.results`, `.changed`, `.item`, `.loop`, `.run` (plus `.targets`, `.primary`, `.others`, `.removed`, `.steps` inside `DeployAction`).

Use `spec.pathPrepend` (supported on both `NodeRecipe` and `DeployAction`) to prepend directories to `PATH` without overwriting the host `PATH` (for example `/snap/bin` or `/usr/local/bin`).

### Curated Hermetic Functions

- **Defaults & checks:** `default`, `required`, `empty`, `coalesce`, `ternary`, `fail`
- **Strings:** `join`, `split`, `upper`, `lower`, `trim`, `trimPrefix`, `trimSuffix`, `replace`, `contains`, `hasPrefix`, `hasSuffix`, `printf`, `indent`, `nindent`
- **Quoting & encoding:** `shellQuote`, `quote`, `squote`, `toJson`, `toYaml`, `fromJson`, `fromYaml`, `b64enc`, `b64dec`
- **Lists & maps:** `list`, `dict`, `concat`, `first`, `last`, `rest`, `initial`, `uniq`, `sortAlpha`, `has`, `hasKey`, `keys`, `pluck`, `index`, `len`
- **Nodes:** `where`, `whereIn`, `exclude`, `ips`, `publicIPs`, `zones`, `byName`
- **Numbers:** `add`, `sub`, `mul`, `div`, `mod`, `max`, `min`, `atoi`, `toString`
- **Network & hashing:** `cidrHost`, `cidrContains`, `sha256sum`

## Resource Types

| Type | Key Fields | Purpose |
| --- | --- | --- |
| `exec` | `command` \| `argv` \| `script`, `interpreter`, `env`, `user`, `cwd`, `timeout`, `retries`, `creates`, `unless`, `onlyIf`, `sensitive` | Run any command or script |
| `download` | `url`, `dest`, `sha256`, `mode`, `extract.files`, `extract.strip`, `headers` | Fetch and unpack artifacts idempotently |
| `file` | `path`, `content`, `source`, `mode`, `state` | Manage whole files |
| `file.block` | `path`, `marker`, `content`, `state` | Own a marked block inside a file |
| `directory` | `path`, `mode`, `state` | Ensure a directory |
| `package` | `names`, `state`, `manager: auto\|apt\|dnf\|snap`, `options` | Install/remove OS or snap packages |
| `package.update` | `maxAgeHours`, `upgrade` | Refresh package indexes and optionally upgrade |
| `service` | `name`, `enabled`, `state` | Manage systemd units |
| `sysctl` | `key`, `value` | Manage kernel parameters |
| `disk` | `device` (`auto` \| `/dev/...`), `logical`, `lun`, `gcpName`, `volumeID`, `partition: gpt\|none`, `fsType: ext4\|xfs`, `label`, `optional` | Partition and format attached data disks idempotently (refuses root/boot/swap; container no-op) |
| `mount` | `source` (`UUID=...` \| `LABEL=...` \| `/dev/...` \| `disk:<id>`), `path`, `fsType`, `options`, `owner`, `mode`, `state: mounted\|unmounted\|absent`, `optional` | Mount filesystems and persist UUID entries in `/etc/fstab` (auto-edges to `disk:<id>`) |
| `fact` | `values`, or `command` + `key` + `parse: text\|json` | Publish custom facts under `.facts.custom` |
| `assert` | `that`, `message` | Fail early on invalid facts or params |
| `wait` | `tcp` \| `http` \| `command`, `timeout`, `interval` | Wait for readiness |

## Common Resource Keys

- `when`: skip unless true (bare expression in `v1alpha2`, expr-lang in `v1alpha1`)
- `requires`: dependency IDs (requiring a looped ID waits for all expanded items; empty loops satisfy `requires`)
- `loop`, `loopKey`: expand into `<id>[<key>]` resources
- `register`: store `rc`, `stdout` (capped at 64 KiB), `stderr`, `changed` in `.results.<name>`
- `once`: `true` (run once ever per key) or `inputs` (rerun only when rendered inputs change)
- `notify`, `handler: true`: handlers run once at the end of the recipe/step only when notified by a changed resource
- `onFailure`: `stop` (default) or `continue`

## CLI

```sh
nimbus recipe validate -f recipe.yaml
nimbus recipe render couchbase-server --set my-set --node db-0
nimbus recipe list --source ops
```
