#!/usr/bin/env bash
#
# This file is part of the KubeVirt project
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
#
# Copyright the KubeVirt Authors.
#
#

set -euo pipefail

WORK_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
BASE_DIR="$(cd "${WORK_DIR}/../deploy" && pwd)"

function usage {
    cat <<EOF
usage: $0 [-d] {kubevirt-prow-control-plane|testing}
  -d  Render without applying. For production, report only whether rendering succeeded.
EOF
}

dry_run=false
while getopts "d" opt; do
    case "${opt}" in
        d )
            dry_run=true
            ;;
        \? )
            usage
            exit 1
            ;;
    esac
done
shift "$((OPTIND - 1))"

if [[ $# -ne 1 ]]; then
    usage >&2
    exit 1
fi

environment="$1"
overlay_dir="${BASE_DIR}/overlays/${environment}"

case "${environment}" in
    kubevirt-prow-control-plane)
        project_infra_root=$(cd "${WORK_DIR}/../../../../.." && pwd)
        secrets_dir="${overlay_dir}/secrets"
        export GIT_ASKPASS="${GIT_ASKPASS:-${project_infra_root}/hack/git-askpass.sh}"
        source "${project_infra_root}/hack/manage-secrets.sh"
        decrypt_secrets

        populate_grafana_secrets "${secrets_dir}" "${secrets_repo_dir}/secrets/grafana"
        if [[ "${dry_run}" != true ]]; then
            export KUBECONFIG="${secrets_dir}/kubeconfig"
            cp -f "${secrets_repo_dir}/secrets/kubeconfigs/${environment}" "${KUBECONFIG}"
            chmod 400 "${KUBECONFIG}"
        fi
        cleanup_secrets

        if [[ "${dry_run}" == true ]]; then
            if ! kubectl kustomize "${overlay_dir}" >/dev/null 2>&1; then
                echo 'Grafana production overlay failed to render.' >&2
                exit 1
            fi
            echo 'Grafana production overlay rendered successfully.'
            exit 0
        fi

        # kubectl apply errors can include the contents of Secret patches.
        if kubectl apply -k "${overlay_dir}" >/dev/null 2>&1; then
            echo 'Applied the Grafana production overlay.'
        else
            apply_status=$?
            printf 'Grafana production apply failed (kubectl exit code %s). Output was suppressed because it can contain Secret values.\n' "${apply_status}" >&2
            exit "${apply_status}"
        fi
        ;;
    testing)
        if [[ "${dry_run}" == true ]]; then
            kubectl kustomize "${overlay_dir}"
            exit 0
        fi
        kubectl apply -k "${overlay_dir}"
        ;;
    *)
        usage >&2
        exit 1
        ;;
esac

kubectl wait --timeout 60s --for=jsonpath='{.status.stage}'=complete -n monitoring grafana grafana
kubectl rollout status -w deployment grafana-deployment -n monitoring
