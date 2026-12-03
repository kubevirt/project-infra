#!/usr/bin/env bash

# This file is part of the KubeVirt project
#
# Licensed under the Apache License, Version 2.0 (the "License");
# you may not use this file except in compliance with the License.
# You may obtain a copy of the License at
#
#      http://www.apache.org/licenses/LICENSE-2.0
#
# Unless required by applicable law or agreed to in writing, software
# distributed under the License is distributed on an "AS IS" BASIS,
# WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
# See the License for the specific language governing permissions and
# limitations under the License.
#
# Copyright the KubeVirt Authors.

set -eu -o pipefail

base_dir=$(realpath "$(dirname "${BASH_SOURCE[0]}")")
project_infra_root=${base_dir%/*}
source "${project_infra_root}/hack/manage-secrets.sh"

usage() {
    cat <<EOF
usage: $0 <kubeconfig_output_path> [<secrets-dir; default "../secrets">]

EOF
}

main() {
    if [[ $# -lt 1 ]]; then
        usage
        echo "no kubeconfig output path given" >&2
        return 64
    fi

    kubeconfig_output_path="$1"
    if [ -f "$kubeconfig_output_path" ]; then
        usage
        echo "file $kubeconfig_output_path exists" >&2
        return 64
    fi

    if [[ $# -gt 1 ]]; then
        secrets_repo_dir="$2"
    else
        secrets_repo_dir="$(realpath "$project_infra_root/../secrets")"
    fi
    if [ ! -d "$secrets_repo_dir" ]; then
        usage
        echo "directory $secrets_repo_dir does not exist" >&2
        return 64
    fi

    generate_consolidated_kubeconfig "$secrets_repo_dir" "$kubeconfig_output_path"
}

main "$@"
