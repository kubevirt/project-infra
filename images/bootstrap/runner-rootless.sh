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

# Rootless counterpart of runner-rootful.sh: the podman service and every
# nested container run as the unprivileged container user instead of root.
# Dispatched from runner.sh whenever the effective uid is not 0.

# Ensure a writable HOME: non-root containers may be started without HOME set
# (or with HOME=/), e.g. under arbitrary-uid orchestration. Fall back to the
# account's home directory, then to /tmp.
if [[ -z "${HOME:-}" || "${HOME}" == "/" ]]; then
    HOME="$(getent passwd "$(id -u)" 2>/dev/null | cut -d: -f6)"
fi
export HOME="${HOME:-/tmp}"
mkdir -p "${HOME}"

# No systemd-logind inside a container: keep the socket dir under /tmp.
export XDG_RUNTIME_DIR="${XDG_RUNTIME_DIR:-/tmp/xdg-runtime-$(id -u)}"
mkdir -p "${XDG_RUNTIME_DIR}"
chmod 0700 "${XDG_RUNTIME_DIR}"

# Give bazel a well defined output_user_root directory independent of the user
# used in the image. This allows mounting an emptyDir at this location, instead
# of writing into the container overlay.
# Unlike the rootful runner we cannot write /etc/bazel.bazelrc; the per-user
# ~/.bazelrc entry is sufficient for a single-user container.
mkdir -p /tmp/cache/bazel
echo "startup --output_user_root=/tmp/cache/bazel" >> "${HOME}/.bazelrc"

# Check if the job has opted-in to bazel remote caching and if so generate
# .bazelrc entries pointing to the remote cache. Note: create_bazel_cache_rcs.sh
# also appends to /etc/bazel.bazelrc, which is not writable for non-root; the
# failure is harmless because --remote_local_fallback is set.
export BAZEL_REMOTE_CACHE_ENABLED=${BAZEL_REMOTE_CACHE_ENABLED:-false}
if [[ "${BAZEL_REMOTE_CACHE_ENABLED}" == "true" ]]; then
    echo "Bazel remote cache is enabled, generating .bazelrcs ..."
    /usr/local/bin/create_bazel_cache_rcs.sh
fi

# Setup custom certificates for the container registry mirror.
# Unlike the rootful runner we cannot write to /etc/pki or run update-ca-trust
# as non-root. Instead, build a user-writable bundle (system roots plus the
# job CA) and point OpenSSL-based tools (curl, git and the podman service
# doing registry pulls) at it via SSL_CERT_FILE. This must happen before the
# service starts so that it inherits the trust configuration.
setup_ca(){
    if [[ -n "${CA_CERT_FILE:-}" && -f "${CA_CERT_FILE}" ]]; then
        echo "Adding ${CA_CERT_FILE} as a trusted root CA"
        local ca_bundle="${XDG_RUNTIME_DIR}/ca-bundle.crt"
        # the system bundle location varies across base images
        local system_bundle=""
        local candidate
        for candidate in \
            /etc/pki/tls/certs/ca-bundle.crt \
            /etc/ssl/certs/ca-bundle.crt \
            /etc/pki/ca-trust/extracted/pem/tls-ca-bundle.pem; do
            if [[ -f "${candidate}" ]]; then
                system_bundle="${candidate}"
                break
            fi
        done
        if [[ -z "${system_bundle}" ]]; then
            echo "ERROR: no system CA bundle found" >&2
            exit 1
        fi
        if ! cat "${system_bundle}" > "${ca_bundle}"; then
            echo "ERROR: cannot read the system CA bundle ${system_bundle}" >&2
            exit 1
        fi
        if ! cat "${CA_CERT_FILE}" >> "${ca_bundle}"; then
            echo "ERROR: cannot append ${CA_CERT_FILE} to the CA bundle" >&2
            exit 1
        fi
        export SSL_CERT_FILE="${ca_bundle}"
    fi
}

# runs the podman service cleanup, debugs remaining resources
cleanup() {
    if [[ -n "${PODMAN_PID:-}" ]] && kill -0 "${PODMAN_PID}" 2>/dev/null; then
        echo "Cleaning up after podman"
        kill "${PODMAN_PID}" 2>/dev/null || true
        wait "${PODMAN_PID}" 2>/dev/null || true
    fi
}

# setup certificates before anything gets started
setup_ca

# NOTE: the rootful runner additionally enables IPv6 via sysctl. That requires
# write access to /proc/sys, which non-root containers do not have. Nested
# containers create their own (user-namespace owned) network namespaces and
# set up the sysctls they need themselves.

export PODMAN_IN_CONTAINER_ENABLED=${PODMAN_IN_CONTAINER_ENABLED:-false}
if [[ "${PODMAN_IN_CONTAINER_ENABLED}" == "true" ]]; then
    echo "Podman in Container enabled, initializing rootless podman service ..."

    PODMAN_SOCKET_DIR="${XDG_RUNTIME_DIR}/podman"
    mkdir -p "${PODMAN_SOCKET_DIR}"
    PODMAN_SOCKET="${PODMAN_SOCKET_DIR}/podman.sock"
    PODMAN_LOG="${XDG_RUNTIME_DIR}/podman-service.log"

    echo "Starting rootless podman service at ${PODMAN_SOCKET} ..."
    env \
        HTTP_PROXY="${CONTAINER_HTTP_PROXY:-}" \
        HTTPS_PROXY="${CONTAINER_HTTPS_PROXY:-}" \
        NO_PROXY="${CONTAINER_NO_PROXY:-}" \
        KIND_EXPERIMENTAL_PROVIDER=podman \
        podman system service \
                -t 0 \
                unix://${PODMAN_SOCKET} \
                >"${PODMAN_LOG}" 2>&1 &
    PODMAN_PID=$!

    # the service can be started but the socket not ready, wait for ready
    WAIT_N=0
    MAX_WAIT=30
    while true; do
        # wait for podman socket to be ready
        if curl --fail --unix-socket "${PODMAN_SOCKET}" http://d/v3.0.0/libpod/info >/dev/null 2>&1; then
            break
        fi
        if ! kill -0 "${PODMAN_PID}" 2>/dev/null; then
            echo "Rootless podman service died during startup:"
            cat "${PODMAN_LOG}"
            exit 1
        fi
        if [[ ${WAIT_N} -lt ${MAX_WAIT} ]]; then
            WAIT_N=$((WAIT_N+1))
            echo "Waiting for podman socket to be ready, sleeping for ${WAIT_N} seconds."
            sleep ${WAIT_N}
        else
            echo "Reached maximum attempts, not waiting any longer..."
            echo "Podman daemon failed to start successfully"
            cat "${PODMAN_LOG}"
            exit 1
        fi
    done

    # kubevirtci locates the service via KUBEVIRTCI_PODMAN_SOCKET; CONTAINER_HOST
    # lets a bare `podman --remote` client find the same socket.
    export KUBEVIRTCI_PODMAN_SOCKET="${PODMAN_SOCKET}"
    export CONTAINER_HOST="unix://${PODMAN_SOCKET}"

    printf '=%.0s' {1..80}; echo
    echo "Done setting up podman in container."
    printf '=%.0s' {1..80}; echo
fi

trap cleanup EXIT INT TERM

# add $GOPATH/bin to $PATH
export PATH="${GOPATH}/bin:${PATH}"
mkdir -p "${GOPATH}/bin" 2>/dev/null || true
# Add gcloud utilities to $PATH
if [[ -f /google-cloud-sdk/path.bash.inc ]]; then
    source /google-cloud-sdk/path.bash.inc
fi
# Authenticate gcloud, allow failures
if [[ -n "${GOOGLE_APPLICATION_CREDENTIALS:-}" ]]; then
  gcloud auth activate-service-account --key-file="${GOOGLE_APPLICATION_CREDENTIALS}" || true
fi

# Kind cluster providers expect /var/log/audit to be present
mkdir -p /var/log/audit 2>/dev/null || true

# Set up Container Registry Auth file
mkdir -p "${HOME}/containers" && echo "{}" > "${HOME}/containers/auth.json"
export REGISTRY_AUTH_FILE="${HOME}/containers/auth.json"
# Bazel push expects credentials to be available at ${HOME}/.docker/config.json
mkdir -p "${HOME}/.docker" && ln -sf "${REGISTRY_AUTH_FILE}" "${HOME}/.docker/config.json"

# Use a reproducible build date based on the most recent git commit timestamp.
SOURCE_DATE_EPOCH=$(git log -1 --pretty=%ct || true)
export SOURCE_DATE_EPOCH

# Podman v5 has a deprecation warning for cgroups v1
# Ignore warning to reduce noise in job logs
export PODMAN_IGNORE_CGROUPSV1_WARNING=true

# run setup mixins (all of them, in directory order)
for file in $(find /etc/setup.mixin.d/ -maxdepth 1 -name '*.sh' 2>/dev/null); do
    # shellcheck disable=SC1090
    source "$file"
done

# actually start bootstrap and the job
set -o xtrace
"$@"
EXIT_VALUE=$?
set +o xtrace

# run teardown mixins (all of them, in directory order)
for file in $(find /etc/teardown.mixin.d/ -maxdepth 1 -name '*.sh' 2>/dev/null); do
    # shellcheck disable=SC1090
    source "$file"
done

# preserve exit value from job / bootstrap
exit ${EXIT_VALUE}
