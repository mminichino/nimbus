# Contributing to Nimbus

Thanks for your interest in contributing.

## Development setup

1. Install Go (see `go.mod` for the pinned toolchain).
2. Clone the repo and run `make build test lint`.
3. Use branch names of the form `mm--short-description` (or your initials) for PRs.

## Guidelines

- Keep changes focused and covered by tests.
- Every `.go` file must carry an SPDX header: `// SPDX-License-Identifier: Apache-2.0`.
- Dependencies must be Apache-2.0, MIT, BSD-2-Clause, BSD-3-Clause, ISC, or MPL-2.0.
  GPL (including linking mgmt) is not allowed; `make licenses` enforces this.
- Prefer small PRs that leave `make build lint test licenses` green.

## Pull requests

1. Open a PR against `main`.
2. Fill in a short summary and test plan.
3. Ensure CI is green before requesting review.

## Code of conduct

See [CODE_OF_CONDUCT.md](CODE_OF_CONDUCT.md).
