# Recipe Sources (`kind: Source`)

Recipes, actions, and profiles can be loaded from built-ins, the local state store, local files, or registered Git/directory sources with independent per-item semantic versioning.

## Repository Layout

```text
my-recipes/
  nimbus-source.yaml                 # optional: description, minNimbusVersion
  recipes/
    couchbase-server/
      1.0.0/
        recipe.yaml                  # kind: NodeRecipe, metadata.version: 1.0.0
        files/                       # optional assets for file.source
  actions/
    couchbase-cluster/
      1.0.0/
        action.yaml                  # kind: DeployAction
  profiles/
    app-node/
      2.1.0/
        profile.yaml                 # kind: Profile
```

## References

| Reference | Resolution |
| --- | --- |
| `ops:couchbase-server@^1.0` | Highest `1.x` version in source `ops` |
| `ops:couchbase-server@1.0.0` | Exact version |
| `ops:couchbase-server` | Highest version (prints a warning to pin) |
| `couchbase-server@^1.0` | Built-ins, then state store, then registered sources (error if ambiguous across two sources) |
| `./path/recipe.yaml` | Local file read on every run |

Supported semver constraints: `^`, `~`, `>=`, `<=`, `>`, `<`, `=`, `||`, `*`, exact.

## Fetching & Pinning

- `github.com` repositories download via the GitHub tarball API using `auth.token`, `GITHUB_TOKEN`, or `gh auth token`.
- Other Git hosts use `git`.
- Local directories are read live.
- Snapshots are cached under `~/.nimbus/cache/sources/<host>/<owner>/<repo>/<sha>/`. If a remote source is unreachable and a cached SHA exists, Nimbus uses the cache and warns.

## CLI

```sh
nimbus source add ops https://github.com/example/nimbus-recipes --ref main
nimbus source add -f ops-source.yaml
nimbus source add dev ./my-recipes
nimbus source list
nimbus source update ops [--ref v2]
nimbus source remove ops
nimbus source validate [dir] [--base origin/main]
nimbus recipe list --source ops
```

`nimbus source validate --base <git-ref>` enforces that published `<name>/<semver>` directories have not been modified since `<git-ref>`.
