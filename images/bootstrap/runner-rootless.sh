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
# account's home directory, then to /workspace (created mode 1777 by the
# Containerfile).
if [[ -z "${HOME:-}" || "${HOME}" == "/" ]]; then
    HOME="$(getent passwd "$(id -u)" 2>/dev/null | cut -d: -f6)"
fi
export HOME="${HOME:-/workspace}"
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
# as non-root. Instead, install the job CA into a user-writable certificate
# directory and point OpenSSL-based tools (curl, git, wget) at it via
# SSL_CERT_DIR. Setting SSL_CERT_DIR replaces the default trust store
# entirely, so the system certificate directory has to stay in the list to
# preserve the public roots. This must happen before the service starts so
# that it inherits the trust configuration.
#
# NOTE: containers/image - the registry client inside the podman service -
# was verified (podman 6.2.1) to ignore both SSL_CERT_FILE and SSL_CERT_DIR,
# so registry pulls do not pick the job CA up this way: a TLS-intercepting
# registry mirror (preset-docker-mirror-proxy) cannot be trusted rootlessly
# yet. Rootful jobs get that via the system trust store; doing it rootlessly
# needs a certs.d-based mechanism (future work).
setup_ca(){
    if [[ -n "${CA_CERT_FILE:-}" && -f "${CA_CERT_FILE}" ]]; then
        echo "Adding ${CA_CERT_FILE} as a trusted root CA"
        local extra_cert_dir="${XDG_RUNTIME_DIR}/pki/certs"
        mkdir -p -m0700 "${extra_cert_dir}" || exit 1
        install -p -m0644 "${CA_CERT_FILE}" "${extra_cert_dir}/" || exit 1
        # OpenSSL locates certificates in a directory by hash symlink
        openssl rehash "${extra_cert_dir}" || exit 1
        # openssl version -d prints OPENSSLDIR; the hashed system
        # certificates live in its certs/ subdirectory
        local system_cert_dir
        system_cert_dir="$(openssl version -d | awk -F ': ' '{ print $NF }' | tr -d '"')/certs"
        if [[ ! -d "${system_cert_dir}" ]]; then
            echo "ERROR: system certificate directory ${system_cert_dir} not found" >&2
            exit 1
        fi
        if [[ -z "${SSL_CERT_DIR-}" ]]; then
            SSL_CERT_DIR="${system_cert_dir}"
        fi
        SSL_CERT_DIR="${SSL_CERT_DIR}:${extra_cert_dir}"
        export SSL_CERT_DIR
    fi
}

# runs the podman service cleanup, debugs remaining resources
cleanup() {
    if [[ -n "${PODMAN_PID:-}" ]] && kill -0 "${PODMAN_PID}" 2>/dev/null; then
        echo "Cleaning up after podman"
        kill "${PODMAN_PID}" 2>/dev/null || true
        # The service is a direct child of this shell (it is started with &
        # below, without a subshell), so wait reaps it. This differs from the
        # rootful runner, whose service is started inside a subshell and gets
        # re-parented, making wait on its pidfile PID a no-op there.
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
    # NOTE: KIND_EXPERIMENTAL_PROVIDER is deliberately not set here: it is a
    # kind variable, not a podman service one, and kubevirtci exports it
    # itself (cluster-up/cluster/kind/common.sh derives it from detect_cri).
    env \
        HTTP_PROXY="${CONTAINER_HTTP_PROXY:-}" \
        HTTPS_PROXY="${CONTAINER_HTTPS_PROXY:-}" \
        NO_PROXY="${CONTAINER_NO_PROXY:-}" \
        podman system service \
                -t 0 \
                unix://${PODMAN_SOCKET} \
                >"${PODMAN_LOG}" 2>&1 &
    PODMAN_PID=$!

    # the service can be started but the socket not ready yet: let curl retry
    # while the service initializes (--retry-all-errors also covers the
    # connection-refused window before the socket file appears)
    if ! curl --fail --silent --show-error \
              --unix-socket "${PODMAN_SOCKET}" \
              --retry 60 --retry-all-errors --retry-delay 1 --retry-max-time 120 \
              -o /dev/null http://d/v3.0.0/libpod/info; then
        echo "Rootless podman service failed to start:" >&2
        cat "${PODMAN_LOG}" >&2
        exit 1
    fi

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
