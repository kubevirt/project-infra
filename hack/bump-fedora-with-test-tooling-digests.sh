#!/usr/bin/env bash
# Copyright 2026 The KubeVirt Authors.
#
# Licensed under the Apache License, Version 2.0 (the "License");
# you may not use this file except in compliance with the License.
# You may obtain a copy of the License at
#
#     http://www.apache.org/licenses/LICENSE-2.0
#
# Unless required by applicable law or agreed to in writing, software
# distributed under the License is distributed on an "AS IS" BASIS,
# WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
# See the License for the specific language governing permissions and
# limitations under the License.

# Update kubevirt's MODULE.bazel with the per-arch digests of a published
# quay.io/kubevirtci/fedora-with-test-tooling multi-arch image.

set -euo pipefail

usage() {
    cat <<EOF
usage: $0 <image-tag> <path-to-MODULE.bazel>
EOF
}

if [ "$#" -ne 2 ]; then
    usage >&2
    exit 1
fi

readonly tag=$1
readonly module=$2
readonly image=quay.io/kubevirtci/fedora-with-test-tooling

if [ ! -f "${module}" ]; then
    echo "MODULE.bazel not found at ${module}" >&2
    exit 1
fi

manifest=$(skopeo inspect --raw "docker://${image}:${tag}")

for arch in amd64 arm64 s390x; do
    digest=$(
        jq -er --arg arch "${arch}" \
            '.manifests[] | select(.platform.architecture == $arch) | .digest' \
            <<<"${manifest}"
    )
    if [[ ! "${digest}" =~ ^sha256:[0-9a-f]{64}$ ]]; then
        echo "Invalid ${arch} digest for ${image}:${tag}: ${digest}" >&2
        exit 1
    fi

    case "${arch}" in
        amd64) name=fedora_with_test_tooling ;;
        arm64) name=fedora_with_test_tooling_aarch64 ;;
        s390x) name=fedora_with_test_tooling_s390x ;;
    esac

    sed -i \
        "/^[[:space:]]*name = \"${name}\",[[:space:]]*$/,/^)/ \
         s|^[[:space:]]*digest = \".*\",[[:space:]]*$|    digest = \"${digest}\",|" \
        "${module}"
done
