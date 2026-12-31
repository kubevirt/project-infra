# push-test-metrics

Pushes the test runtimes as metrics to a push-gateway, so that we can visualize the test runtimes in a grafana dashboard.

## How it works

Fetches the latest run from the given periodic job, downloads the `junit.xml` from the job run, and parses the file.

Without `--job-name` flags the periodic jobs to scan get derived from
[`kubevirt-periodics.yaml`](../../github/ci/prow-deploy/files/jobs/kubevirt/kubevirt/kubevirt-periodics.yaml)
so that the pushed metrics always cover the current e2e sig lanes.

Then Histogram `ci_test_runtime_seconds_total` (so we have buckets of test runtimes) and Summary `ci_test_runtime_seconds` per test are created. From these we can create panels to show test runtimes and heatmaps.

![test_time.png](test_time.png)

![heatmap.png](heatmap.png)
