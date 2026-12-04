# Exit codes

`nimbus` maps errors to stable exit codes so scripts can branch on failure class.

| Code | Constant | Meaning |
|---:|---|---|
| 0 | `ExitOK` | Success |
| 1 | `ExitInternal` | Unexpected internal error |
| 2 | `ExitUserInput` | Invalid flags, names, specs, or config |
| 3 | `ExitNotFound` | Missing set, key, or config value |
| 4 | `ExitConflict` | CAS / lock conflict (another process or stale revision) |
| 10 | `ExitCloudTransient` | Retryable cloud API error |
| 11 | `ExitCloudPermanent` | Non-retryable cloud API error |
| 12 | `ExitQuota` | Cloud quota exceeded |
| 13 | `ExitAuth` | Cloud authentication / authorization failure |
