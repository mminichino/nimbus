# Release process

Nimbus follows semantic versioning. `0.x` versions are marked as GitHub pre-releases automatically by GoReleaser (`prerelease: auto`).

## Automatic release on `main` (recommended)

1. Ensure tests and lint are green (`go test ./...`, `make lint`, `make e2e`).
2. Bump the semantic version in the root `VERSION` file (for example, `0.2.0` or `0.2.0-rc.1`) in your pull request and merge to `main`.
3. On merge/push to `main` when `VERSION` changes, the [release workflow](../.github/workflows/release.yml):
   - Validates the semver string in `VERSION`.
   - Checks whether tag `v<VERSION>` already exists (if so, skips cleanly).
   - Creates and pushes annotated tag `v<VERSION>` to the repository.
   - Runs [GoReleaser](https://goreleaser.com/) to build and publish a GitHub Release with:
     - `nimbus` binaries (linux/darwin/windows × amd64/arm64)
     - `nimbus-agent` (linux/amd64)
     - `checksums.txt` and an SBOM
     - `.deb` / `.rpm` packages

## Manual tag release

Pushing a `v*` tag directly still triggers the same GoReleaser workflow:

```bash
git tag -a v0.1.0-rc.1 -m "v0.1.0-rc.1"
git push origin v0.1.0-rc.1
```

## Version stamping

Builds set `internal/version` via `-ldflags` (`make build` uses the exact git tag or `VERSION`). `nimbus version` prints a **pre-1.0** notice when the version is `0.x` or `dev`.

## Not yet in CI

- OIDC federation to cloud test accounts
- Nightly full multi-cloud E2E matrix
- Cosign keyless signing (documented as a follow-up)
