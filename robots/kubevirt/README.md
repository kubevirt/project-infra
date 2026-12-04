# robots/kubevirt

Provides commands to manipulate the SIG testing job definitions that execute the functional tests for kubevirt/kubevirt.

## Presubmit lane lifecycle

Managed presubmits are compute parallel, compute serial, network full, network
smoke, operator, and storage. Periodic jobs retain the four unsplit SIG suites.
Architecture-specific, migration, performance, and other special-purpose jobs
are not automatically promoted or retired by this lifecycle.

Execution ownership and merge requirements are separate:

| State                     | `always_run` | `optional` | `run_before_merge` | Phase annotation |
| ------------------------- | ------------ | ---------- | ------------------ | ---------------- |
| Staged provider           | false        | true       | false              | absent           |
| Trial, phased lanes       | false        | true       | false              | `"1"` by default |
| Required, phased lanes    | false        | false      | true               | `"1"` by default |
| Required, full network    | false        | false      | true               | absent           |

Copying a provider does not activate it. An explicit, reviewed trial opts the
phased lanes into status-driven execution. Full network stays optional and
manual during the trial, then becomes required and review-gated. Promotion
preserves existing valid positive phase annotations rather than resetting them.

`skip_report` must be false for active coverage. Optionality does not exclude a
job from phase completion: a failing optional trial can block later annotated
phases. See the [phased plugin documentation][phased] for status progression,
review-label triggering, recovery, and the distinction from legacy "phase 2".

## Commands provided

### `kubevirt check providers`

`kubevirt check providers` checks the usage of kubevirtci providers for periodic and presubmit jobs for kubevirt/kubevirt

For each of the periodics and presubmits for kubevirt/kubevirt it matches the TARGET env variable value of all containers specs against the provider name pattern and records all matches.
It then generates a list of used providers, separated in unsupported and supported ones.

```
Usage:
kubevirt check providers [flags]

Flags:
--fail-on-unsupported-provider-usage           Whether to exit with non zero exit code in case an unsupported provider usage is detected (default true)
-h, --help                                         help for providers
--job-config-path-kubevirt-periodics string    The path to the kubevirt periodic job definitions
--job-config-path-kubevirt-presubmits string   The path to the kubevirt presubmit job definitions
--output-file string                           Path to output file, if not given, a temporary file will be used
--overwrite                                    Whether to overwrite output file

Global Flags:
--dry-run                    Whether the file should get modified or just modifications printed to stdout. (default true)
--github-endpoint string     GitHub's API endpoint (may differ for enterprise). (default "https://api.github.com/")
--github-token-path string   Path to the file containing the GitHub OAuth secret. (default "/etc/github/token")
```

### `kubevirt check presubmits`

`kubevirt check presubmits` validates compute targets, network smoke coherence,
and phase scheduling.

For the latest Kubernetes version found in the presubmit job definitions, it checks that
the sig-compute lane is properly split into serial and parallel targets, and that no bare
sig-compute target exists.
It also checks that required network smoke matches the full lane's `SKIP_SMOKE`
configuration, phased jobs report statuses, later phases do not run immediately,
and required later-phase jobs remain selected for Tide batches.

```
Usage:
kubevirt check presubmits [flags]

Flags:
-h, --help                                         help for presubmits
    --job-config-path-kubevirt-presubmits string   The path to the kubevirt presubmit job definitions

Global Flags:
    --dry-run                    Whether the file should get modified or just modifications printed to stdout. (default true)
    --github-endpoint string     GitHub's API endpoint (may differ for enterprise). (default "https://api.github.com/")
    --github-token-path string   Path to the file containing the GitHub OAuth secret. (default "/etc/github/token")
```

### `kubevirt copy jobs`

`kubevirt copy jobs` creates copies of the periodic and presubmit SIG jobs for latest kubevirtci providers

For each managed presubmit lane and each of the four periodic SIG suites,
it checks whether a job to run with the latest k8s version exists.
If not, it copies the existing job for the previously latest kubevirtci provider and
adjusts it to run with an eventually soon-to-be-existing new kubevirtci provider.

Presubmit jobs will be created with:

```yaml
always_run: false
optional: true
run_before_merge: false
```

Their phase annotation is removed, so phased cannot request them before provider
readiness is reviewed. Unrelated annotations and pod configuration are retained.

```
Usage:
kubevirt copy jobs [flags]

Flags:
-h, --help                                         help for jobs
--job-config-path-kubevirt-periodics string    The path to the kubevirt periodic job definitions
--job-config-path-kubevirt-presubmits string   The path to the kubevirt presubmit job definitions
--k8s-release-semver string                    The semver of the k8s release to create the jobs for, or (as default) empty string to create for latest release

Global Flags:
--dry-run                    Whether the file should get modified or just modifications printed to stdout. (default true)
--github-endpoint string     GitHub's API endpoint (may differ for enterprise). (default "https://api.github.com/")
--github-token-path string   Path to the file containing the GitHub OAuth secret. (default "/etc/github/token")
```

### `kubevirt get periodics`

`kubevirt get periodics` describes periodic job definitions in project-infra for kubevirt/kubevirt repo

It reads the job configurations for kubevirt/kubevirt e2e periodic jobs, extracts information and creates a table in
html format, so that we can quickly see which job is running how often and when. Also the table is sorted in running
order, where jobs that run more often are ranked higher in the list.

```
Usage:
kubevirt get periodics [flags]

Flags:
-h, --help                                        help for periodics
--job-config-path-kubevirt-periodics string   The path to the kubevirt periodic job definitions
--output-file string                          The file to write the output to, if empty, a temp file will be generated. If file exits, it will be overwritten

Global Flags:
--dry-run                    Whether the file should get modified or just modifications printed to stdout. (default true)
--github-endpoint string     GitHub's API endpoint (may differ for enterprise). (default "https://api.github.com/")
--github-token-path string   Path to the file containing the GitHub OAuth secret. (default "/etc/github/token")
```

### `kubevirt get presubmits` 

`kubevirt get presubmits` describes presubmit job definitions in project-infra for kubevirt/kubevirt repo

It reads the job configurations for kubevirt/kubevirt e2e presubmit jobs, extracts information and creates a table in html
format, so that we can quickly see which job is gating the merge and which job is running on every kubevirt/kubevirt PR.

The table is sorted in order gating -> always_run -> conditional_runs -> others and can be filtered by job name.
An `always_run: false` job is not necessarily inactive; consult its phase
annotation and merge requirements as described above.

```
Usage:
kubevirt get presubmits [flags]

Flags:
-h, --help                                         help for presubmits
--job-config-path-kubevirt-presubmits string   The path to the kubevirt presubmits job definitions
--output-file string                           The file to write the output to, if empty, a temp file will be generated. If file exits, it will be overwritten

Global Flags:
--dry-run                    Whether the file should get modified or just modifications printed to stdout. (default true)
--github-endpoint string     GitHub's API endpoint (may differ for enterprise). (default "https://api.github.com/")
--github-token-path string   Path to the file containing the GitHub OAuth secret. (default "/etc/github/token")
```

### `kubevirt remove always_run`

`kubevirt remove always_run` deactivates unsupported presubmits. The legacy
command name is retained, but setting `always_run: false` alone is insufficient:
deactivation also removes phase membership, sets `optional: true`, and clears
`run_before_merge`.

The command targets the fourth latest minor release, outside the supported
three-minor window. It proceeds only when all six latest replacement lanes
exist, report required statuses, and have a valid execution path with batch
coverage. Required phased and review-gated lanes qualify; missing, duplicate,
optional, nonreporting, or invalid replacements block deactivation.

See kubevirt k8s version compatibility: https://github.com/kubevirt/kubevirt/blob/main/docs/kubernetes-compatibility.md#kubernetes-version-compatibility

```text
Usage:
kubevirt remove always_run [flags]

Flags:
--force                                        Skip replacement coverage validation and deactivate immediately
-h, --help                                         help for always_run
--job-config-path-kubevirt-presubmits string   The directory of the kubevirt presubmit job definitions

Global Flags:
--dry-run                    Whether the file should get modified or just modifications printed to stdout. (default true)
--github-endpoint string     GitHub's API endpoint (may differ for enterprise). (default "https://api.github.com/")
--github-token-path string   Path to the file containing the GitHub OAuth secret. (default "/etc/github/token")
```

### `kubevirt remove jobs`

`kubevirt remove jobs` removes presubmit and periodic job definitions for kubevirt for unsupported kubevirtci providers

It removes managed presubmits, including serial and smoke lanes, and the four
periodic SIG suites for the fourth latest minor release. The same latest-version
replacement guard applies as for deactivation. The three supported minors must
also retain their four core SIG presubmits; older versions need not have the
newer serial/smoke layout.

See kubevirt k8s version compatibility: https://github.com/kubevirt/kubevirt/blob/main/docs/kubernetes-compatibility.md#kubernetes-version-compatibility

```
Usage:
kubevirt remove jobs [flags]

Flags:
--force                                        Whether the job definitions should be removed regardless of the state
-h, --help                                         help for jobs
--job-config-path-kubevirt-periodics string    The path to the kubevirt periodic job definitions
--job-config-path-kubevirt-presubmits string   The directory of the kubevirt presubmit job definitions

Global Flags:
--dry-run                    Whether the file should get modified or just modifications printed to stdout. (default true)
--github-endpoint string     GitHub's API endpoint (may differ for enterprise). (default "https://api.github.com/")
--github-token-path string   Path to the file containing the GitHub OAuth secret. (default "/etc/github/token")
```

### `kubevirt require presubmits` 

`kubevirt require presubmits` reconciles an explicit rollout stage for the
managed presubmits. Repeating an identical request is a no-op, independent of job
ordering. It never advances to another stage merely because it was run again.

- `--stage=trial` activates optional, reporting phased lanes after provider
  readiness has been reviewed. Existing required coverage is not demoted.
- `--stage=required` promotes an activated trial and preserves batch selection.
  The immediately preceding version's managed lanes move to review gating; its
  smoke lane becomes optional and manual, and its full network lane stops
  skipping smoke tests. The new full/smoke pair is updated together.
- Without `--stage`, the command only validates an already-required cohort.
  Requesting a trial for already-required coverage does not downgrade it.

All six target lanes must exist with correct targets, main-branch eligibility,
and no path conditions. Duplicate targets or mixed optional/required cohorts
are rejected. The candidate must pass the same validation as
`kubevirt check presubmits` before any changes are applied. Invalid or skipped
version rotations must be reconciled explicitly rather than bypassing checks.

The robot checks configured reporting, not live provider availability or job
health. Reviewers must verify both before merging activation or promotion.
An explicit `--k8s-release-semver` makes generation reproducible without
contacting GitHub; otherwise the latest stable Kubernetes release is selected.

```text
Usage:
kubevirt require presubmits [flags]

Flags:
-h, --help                                         help for presubmits
--job-config-path-kubevirt-presubmits string   The file containing the kubevirt presubmit job definitions
--stage string                                Desired rollout stage: trial or required; omitted only validates required coverage
--k8s-release-semver string                    Explicit Kubernetes major.minor; defaults to latest stable

Global Flags:
--dry-run                    Whether the file should get modified or just modifications printed to stdout. (default true)
--github-endpoint string     GitHub's API endpoint (may differ for enterprise). (default "https://api.github.com/")
--github-token-path string   Path to the file containing the GitHub OAuth secret. (default "/etc/github/token")
```

## Rollout, validation, and recovery

The maintainer carrying out a provider rollout should own its validation and
recovery, coordinating with the Prow job taskforce. Work on a review branch:
these commands edit configuration but do not publish or merge it.

After verifying provider integration and initial manual/periodic results,
activate a trial. Replace `1.38` with the reviewed target version:

```bash
go run ./robots/kubevirt require presubmits \
  --stage=trial --k8s-release-semver=1.38 \
  --github-token-path= --dry-run=false
```

Review and merge the trial change before observing its real results, including
manual full-network coverage. When the trial is ready to gate merges, generate
the required transition:

```bash
go run ./robots/kubevirt require presubmits \
  --stage=required --k8s-release-semver=1.38 \
  --github-token-path= --dry-run=false
```

The [monthly generator][periodics] requests the required stage, then deactivates
unsupported lanes only if reconciliation succeeds. It reuses the existing
`require-kubevirt-presubmits` bot branch and respects `do-not-merge/hold`.
It cannot activate an unready staged cohort as a side effect of its schedule.

Before publishing changes:

1. Run `go test ./pkg/kubevirt/...` and `kubevirt check presubmits` against the
   candidate file. Require the normal `check-prow-config` CI validation as well.
2. Inspect the generated diff for lane ownership, status reporting, smoke/full
   coherence, and batch coverage. Verify that special-purpose lanes are unchanged.
3. Rehearse copy, trial, and required transitions on temporary manifest copies,
   passing explicit file paths and a fixed version. Repeat the final requests
   and compare checksums to confirm they are no-ops.

Writers retain unrelated YAML fields and comments and return byte-identical
no-ops. Actual changes can normalize wrapping or literal indentation. Shared
anchor edits that would affect other jobs are rejected; resolve such aliases
deliberately in a reviewed source change rather than dropping them.

To stop an incorrect proposal, place it on hold. To disable automatic generation
more broadly, remove the monthly periodic through the normal configuration
review/deployment process; do not disable phased itself, which owns existing
test execution. To recover from a bad merged lane transition, restore the
known-good job configuration in a reviewed change, validate it, and observe
status-driven and batch coverage after deployment. Requesting `--stage=trial`
is not a rollback of required coverage.

Exercise recovery first with temporary copies: restore the known-good snapshot,
validate it, and confirm repeated generation is unchanged. Do not force cleanup
or remove replacement guards to make a failing transition proceed.

Building
--------

    make all

will build, test and check the project

See Makefile for details.

[phased]: ../../external-plugins/phased/README.md
[periodics]: ../../github/ci/prow-deploy/files/jobs/kubevirt/project-infra/project-infra-periodics.yaml
