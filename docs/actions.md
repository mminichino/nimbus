# Deploy Actions (`DeployAction`)

A `DeployAction` (`apiVersion: nimbus.dev/v1alpha2`, `kind: DeployAction`) orchestrates ordered post-deploy steps and pre-removal hooks (`onRemove`) on a resource set once every node in its scope has completed `nimbus init` with status `ok`.

## Lifecycle

1. **Gate:** Every node in the action's scope (`actions[].groups`, default all groups) must have `init.status == "ok"` and all `spec.requires` recipes applied. Otherwise the action is recorded as `blocked`.
2. **Facts:** With `spec.facts: refresh`, Nimbus runs read-only `nimbus-agent facts` across scoped nodes in parallel before step 1. Default is `stored`.
3. **Input hash:** Computed from action version, source SHA, resolved params, secret hashes, and scoped node metadata. Unchanged hash + last status `ok` skips the action unless `--force` is given.
4. **Steps:** Steps run serially; multi-node steps run one node at a time. Registered outputs from step N are passed to later steps via `.steps.<step>.nodes`.
5. **State record:** Persisted at `action/<set>/<name>` under the set lock, retaining status, primary, step reports, registered outputs, and `once` markers.

## Targeting with `on:`

- `primary` (default): the action's primary node (first node in scope by group order then index, overridable via `spec.primary` or `--primary`)
- `all`: every node in scope
- `others`: every node in scope except `.primary`
- `group:<name>`: every node in the named group
- `node:<name>`: one named node
- Long form:

```yaml
on:
  groups: [db]
  where: ne .node.zone "us-east-2c"
  select: first   # all (default) | first | last | primary | others | index:N
```

If `on:` matches no nodes, the step is skipped and recorded unless `required: true` is set.

## Remove Hooks (`onRemove`)

`spec.onRemove.steps` run before Nimbus deletes nodes on scale-in (reduced group count or removed group) and on `nimbus destroy` when the set has `runOnDestroy: true`.

- `.removed` contains the leaving nodes.
- `.targets`, `.primary`, and `.others` contain only the remaining nodes.
- A failed `onRemove` halts deletion unless `--force-remove` is passed.

## CLI

```sh
nimbus init <set>                              # node init, then actions (--skip-actions to stop after init)
nimbus action run <set> [name] [--force] [--dry-run] [--primary <node>] [--var k=v] [--reset-once <id>]
nimbus action list
nimbus action show <ref>
nimbus action status <set>
```
