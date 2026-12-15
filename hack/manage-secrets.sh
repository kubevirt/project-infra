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

secrets_repo_dir=$(mktemp -d)

generate_consolidated_kubeconfig(){
    local secrets_repo_dir="$1"
    local kubeconfig_output_path="$2"

    local prow_build_clusters kubeconfig_list

    prow_build_clusters=(
        kubevirt-prow-control-plane
        amd-workloads
        kubevirt-performance
        prow-arm64-workloads
        prow-hyperv-workloads
        prow-s390x-workloads
        prow-workloads
    )

    kubeconfig_list=$(
        printf "${secrets_repo_dir}/secrets/kubeconfigs/%s:" "${prow_build_clusters[@]}"
    )

    KUBECONFIG="${kubeconfig_list}" kubectl config view --flatten --raw > "${kubeconfig_output_path}"

}

decrypt_secrets(){
    git clone --depth 1 https://kubevirt-bot@github.com/kubevirt/secrets "${secrets_repo_dir}"
    gpg --allow-secret-key-import --import /etc/pgp/token

    cd "${secrets_repo_dir}"

    git-crypt unlock

    cd - >/dev/null
}

populate_prow_secrets(){
    local secrets_dir="${1:?}"
    local mirror_secrets_dir="${2:?}"
    local prow_secrets="${3:?}"

    mkdir -p "${secrets_dir}"/creds "${mirror_secrets_dir}"
    chmod 700 "${secrets_dir}" "${secrets_dir}"/creds "${mirror_secrets_dir}"

    # Replace copied directories while preserving generated files.
    rm -rf -- "${secrets_dir:?}"/{prow,prow-staging,slack,tokens} \
        "${secrets_dir:?}"/creds/quay.io "${mirror_secrets_dir:?}"/docker-mirror-proxy

    # Copy bot-token's contents instead of its symlink.
    cp -RL "${secrets_repo_dir}"/secrets/"${prow_secrets}" "${secrets_repo_dir}"/secrets/slack "${secrets_dir}"/

    # Copy other directories.
    cp -R "${secrets_repo_dir}"/creds/quay.io "${secrets_dir}"/creds/
    cp -R "${secrets_repo_dir}"/tokens "${secrets_dir}"/
    cp -R "${secrets_repo_dir}"/secrets/docker-mirror-proxy "${mirror_secrets_dir}"/

    find "${secrets_dir}/${prow_secrets}" "${secrets_dir}"/{slack,creds,tokens} "${mirror_secrets_dir}" -type d -exec chmod 700 {} +
    find "${secrets_dir}/${prow_secrets}" "${secrets_dir}"/{slack,creds,tokens} "${mirror_secrets_dir}" -type f -exec chmod 400 {} +
}

populate_grafana_secrets(){
    local secrets_dir="${1:?}"
    local credentials_dir="${2:?}"
    local grafana_dir="${secrets_dir}/grafana"

    mkdir -p "${secrets_dir}"
    chmod 700 "${secrets_dir}"

    rm -rf -- "${grafana_dir}"
    cp -R "${credentials_dir}" "${grafana_dir}"

    mv "${grafana_dir}/user" "${grafana_dir}/admin-user"
    mv "${grafana_dir}/password" "${grafana_dir}/admin-password"
    mv "${grafana_dir}/prometheus-token" "${grafana_dir}/prom_bearer_token"

    find "${grafana_dir}" -type d -exec chmod 700 {} +
    find "${grafana_dir}" -type f -exec chmod 400 {} +
}

cleanup_secrets(){
    if [ -d "${secrets_repo_dir}" ]; then
        rm -rf "${secrets_repo_dir}"
    fi
}
