# Quick PR-analysis PoC

`/test pull-kubevirt-analyze-pr-builds` collects failed-build evidence, runs
OpenCode with the canonical `analyze-pr-builds` skill, and adds a PR comment.
Each trigger adds a new comment. No custom Prow plugin or Go robot is needed.

The image includes the current ENMAAS-backed `openai`, `anthropic`, and
`enmaas` provider setup. All use `ENMAAS_KEY`. The default model is
`openai/gpt-6.1-sol`; change `OPENCODE_MODEL` in the job to select another.

## Build the image

From the repository root, build the image (amd64 only):

```bash
(cd images && ./publish_image.sh -b ci-health-analyzer quay.io kubevirtci)
```

## Run the job

Trigger it with:

```text
/test pull-kubevirt-analyze-pr-builds
```
