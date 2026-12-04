# Release process (v0.1.0 track)

Nimbus follows semantic versioning. **v0.1.0** is the first public pre-release; `0.x` tags are marked as GitHub pre-releases automatically.

## Cut a pre-release

1. Ensure `main` is green (`go test ./...`, `make lint`, `make e2e` locally).
2. Tag from `main` (release candidates use `-rc.N`):

   ```bash
   git tag -a v0.1.0-rc.1 -m "v0.1.0-rc.1"
   git push origin v0.1.0-rc.1
   ```

3. The [release workflow](../.github/workflows/release.yml) runs [GoReleaser](https://goreleaser.com/) on `v*` tags and publishes:
   - `nimbus` binaries (linux/darwin/windows × amd64/arm64)
   - `nimbus-agent` (linux/amd64)
   - `checksums.txt` and an SBOM
   - optional `.deb` / `.rpm` packages

4. Smoke the published binary against fake or AWS, then promote to `v0.1.0` when ready.

## Version stamping

Builds set `internal/version` via `-ldflags` (`make build` uses `git describe`). `nimbus version` prints a **pre-1.0** notice when the version is `0.x` or `dev`.

## Not yet in CI

- OIDC federation to cloud test accounts
- Nightly full multi-cloud E2E matrix (8.3)
- Cosign keyless signing (documented as a follow-up)