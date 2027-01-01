project-infra images
=================

Contains configurations for container images that are used by KubeVirt CI Prow jobs. Most of the images have corresponding build jobs that are executed after the configuration of an image in one of the subdirectories is changed. The job then will build and push the image to `quay.io/kubevirtci` image registry.

The [CI-health analyzer PoC](ci-health-analyzer/README.md) provides an on-demand
PR failure analysis job. Its image is built and published manually.

`publish_image.sh`
------------------

Builds and publishes a single-arch image to `quay.io` (requires quay credentials).

Example:

```bash
./publish_image.sh -b golang quay.io kubevirtci
```

builds the image in folder `images/golang` and tags it with `quay.io/kubevirtci/golang:v20211232-abcdefgh` where the tag is calculated from date and current git commit id when building.

`publish_multiarch_image.sh`
----------------------------

Builds and publishes multi-architecture images (amd64, arm64, s390x) to `quay.io`. Supports `-a` flag to build amd64 only, `-b` for build-only (no push), and `-l` to use a local base image.


Updating published images
-------------------------

See
* [./hack/update-jobs-with-latest-image.sh](../hack/update-jobs-with-latest-image.sh) for doing a manual update for a selected directory containing job definitions.
* `go run ./robots/image-bumper all` (from the repo root) refreshes kubevirtci references in prow jobs, prow deployment manifests, and tracked Containerfiles/Dockerfiles — this is what [`periodic-project-infra-image-bump`](../github/ci/prow-deploy/files/jobs/kubevirt/project-infra/project-infra-periodics.yaml) runs. Other subcommands: `job-images`, `prow-deployment-images`, `containerfile-images` (same as `bump <subcommand>` when this program is installed as the `bump` binary).

`update-jobs-with-latest-image.sh`
----------------------------------

if you want to update an image to the latest version, you can use the script `update-jobs-with-latest-image.sh like this:

```bash
./hack/update-jobs-with-latest-image.sh gcr.io/k8s-testimages/bootstrap ./github/ci/prow-deploy/files/jobs/kubevirt/cluster-network-addons-operator
```

which then would produce this

```
diff --git a/github/ci/prow-deploy/files/jobs/kubevirt/cluster-network-addons-operator/cluster-network-addons-operator-presubmits.yaml b/github/ci/prow-deploy/files/jobs/kubevirt/cluster-network-addons-operator/cluster-network-addons-operator-presubmits.yaml
index 89e2b8b2..43a5b7f9 100644
--- a/github/ci/prow-deploy/files/jobs/kubevirt/cluster-network-addons-operator/cluster-network-addons-operator-presubmits.yaml
+++ b/github/ci/prow-deploy/files/jobs/kubevirt/cluster-network-addons-operator/cluster-network-addons-operator-presubmits.yaml
@@ -54,7 +54,7 @@ presubmits:
nodeSelector:
type: bare-metal-external
containers:
-          - image: gcr.io/k8s-testimages/bootstrap:v20190516-c6832d9
+          - image: gcr.io/k8s-testimages/bootstrap:v20210913-fc7c4e8
             securityContext:
               privileged: true
             resources:
@@ -86,7 +86,7 @@ presubmits:
nodeSelector:
type: bare-metal-external
containers:
-          - image: gcr.io/k8s-testimages/bootstrap:v20190516-c6832d9
+          - image: gcr.io/k8s-testimages/bootstrap:v20210913-fc7c4e8
             securityContext:
               privileged: true
             resources:
@@ -118,7 +118,7 @@ presubmits:
nodeSelector:
type: bare-metal-external
containers:
-          - image: gcr.io/k8s-testimages/bootstrap:v20190516-c6832d9
+          - image: gcr.io/k8s-testimages/bootstrap:v20210913-fc7c4e8
             securityContext:
               privileged: true
             resources:
```
