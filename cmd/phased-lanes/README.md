# phased-lanes

A CLI tool that renders the Markdown page visualizing the order in which the
[phased external plugin](../../external-plugins/phased/README.md) handles the
presubmit lanes of `kubevirt/kubevirt`:

- [docs/phased-lanes.md](../../docs/phased-lanes.md) - the generated page

The tool evaluates the same lane model the plugin uses (via the shared
`pkg/phased` package): lanes annotated with `phased.kubevirt.io/phase` are
grouped into ascending phases, unannotated required manual jobs form the
label-driven group, and the remaining unannotated lanes are listed as
automatic (always_run or path conditions) or manual-only (optional, explicit
`/test` only). The rendered output is deterministic, so a page that is
up to date produces an empty diff.

The page layout lives in [cmd/page.tmpl](cmd/page.tmpl): `renderDoc` executes
the template with the evaluated lane model.

## Subcommands

- **`update`** - render the page and write it to disk
- **`verify`** - render in memory, compare against the committed page and fail with a diff when it is stale or missing

## Flags

| Flag | Default | Description |
|------|---------|-------------|
| `--input` | `github/ci/prow-deploy/files/jobs/kubevirt/kubevirt/kubevirt-presubmits.yaml` | Input Prow presubmits YAML file path |
| `--repo` | `kubevirt/kubevirt` | Org/repo key of the presubmits to visualize |
| `--output` | `docs/phased-lanes.md` | Output Markdown file path |

## Makefile Targets

```bash
make update-phased-lanes-doc   # Regenerate docs/phased-lanes.md
```

## CI

The `pull-project-infra-check-phased-lanes-doc` presubmit runs this tool's
tests plus `go run ./cmd/phased-lanes verify`, so every lane change must ship
a regenerated page in the same PR.

## Golden test

`cmd/phased-lanes/cmd/testdata/golden-basic.md` is the golden rendering of
`testdata/presubmits-basic.yaml`. Regenerate it after intentional renderer
changes:

```bash
go run ./cmd/phased-lanes update \
  --input cmd/phased-lanes/cmd/testdata/presubmits-basic.yaml \
  --output cmd/phased-lanes/cmd/testdata/golden-basic.md
```
