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
# Exploration lane: install nvidia-dra-driver-gpu into a Kubernetes cluster that
# can see a physical NVIDIA GPU and dump the ResourceSlices that the driver
# publishes. The goal is to see what the slices look like (driver name, device
# names, attributes, capacity) so that DRA e2e tests can be written against them
# later.
#
# Two ways to get the cluster:
#
#   LOCAL_CLUSTER=true   (the Prow job; must run on a node with a GPU)
#       Creates a throw-away cluster on this machine with kubevirtci's
#       `make cluster-up` using the `kind-1.36` provider (kind, Kubernetes 1.36,
#       where DRA is GA and enabled by default), and tears it down on exit.
#       The kind providers know nothing about NVIDIA GPUs, so the script
#         1. makes podman use the NVIDIA container runtime, and
#         2. patches the checked out provider so that the kind config it
#            generates contains the "give this container all GPUs" mount
#       before calling cluster-up. With a single node (KUBEVIRT_NUM_NODES=1) the
#       control-plane node is the GPU node.
#
#   LOCAL_CLUSTER=false  (default; e.g. from a laptop)
#       Uses the cluster ${KUBECONFIG} points at, which must already have GPU
#       nodes with the NVIDIA driver:
#         KUBECONFIG=~/.kube/my-gpu-cluster ./hack/dra-gpu-resourceslice.sh
#
# In both cases the driver is installed as one helm release in its own
# namespace; if that release already exists it is left untouched, and what the
# script installed is uninstalled again on exit (KEEP_DRIVER=true keeps it).
#
# Everything interesting is written to ${ARTIFACTS} so it shows up in Spyglass:
#   preflight/            host GPU and cluster state before the install
#   resourceslices.yaml   full `kubectl get resourceslices -o yaml`
#   resourceslices.json   same, as JSON (handy for jq)
#   resourceslices.txt    one block per device with its attributes
#   deviceclasses.yaml    DeviceClasses registered by the driver
#   cluster-info/         pod listing, describe output, driver and kind logs
#
# The script is intentionally forgiving: every stage logs what happened and the
# artifacts are collected even if the driver install failed. The final exit
# code is non-zero only if no ResourceSlice for the GPU driver showed up.
#
# Tunables (environment variables):
#   LOCAL_CLUSTER          see above (default false)
#   KUBEVIRTCI_DIR         kubevirtci checkout (default ../kubevirtci, cloned
#                          from KUBEVIRTCI_REPO@KUBEVIRTCI_REF if missing)
#   KUBEVIRT_PROVIDER      kubevirtci kind provider (default kind-1.36). Must
#                          call _add_extra_mounts from its up() function.
#   KUBEVIRT_NUM_NODES     number of nodes (default 1)
#   HOST_ROOT              where the host root fs is mounted (default /host)
#   GPU_NODES              space separated node names to label with
#                          nvidia.com/gpu.present=true so that the kubelet
#                          plugin is scheduled on them (default with
#                          LOCAL_CLUSTER=true: the control-plane node). Labels
#                          added are removed again on exit.
#   HELM_VERSION           helm release to download if helm is missing
#                          (default v3.18.4)
#   DRA_DRIVER_CHART       chart reference (default
#                          oci://registry.k8s.io/dra-driver-nvidia/charts/dra-driver-nvidia-gpu,
#                          the kubernetes-sigs/dra-driver-nvidia-gpu chart)
#   DRA_DRIVER_REPO_URL    helm repo URL, only for non-OCI charts (default none)
#   DRA_DRIVER_VERSION     chart version (default 0.5.1), empty = latest
#   DRA_DRIVER_RELEASE     helm release name (default dra-driver-nvidia-gpu)
#   DRA_DRIVER_NAMESPACE   namespace (default dra-driver-nvidia-gpu)
#   DRA_DRIVER_HELM_ARGS   extra args appended to `helm upgrade --install`
#                          (default: featureGates.PassthroughSupport=true and
#                          featureGates.DeviceMetadata=true)
#   DRA_DRIVER_ROOT        nvidiaDriverRoot as seen from the node; default is
#                          auto-detected ("/" or "/host"). Use
#                          /run/nvidia/driver when the GPU operator manages the
#                          driver.
#   DRA_DRIVER_NAME        driver name to look for in ResourceSlices
#                          (default gpu.nvidia.com)
#   GPU_RESOURCES_OVERRIDE the chart only deploys with resources.gpus.enabled
#                          next to no NVIDIA device plugin and wants
#                          gpuResourcesEnabledOverride=true as a confirmation.
#                          auto (default) = set it only if no device plugin is
#                          visible in the cluster; true/false force it.
#   KEEP_DRIVER            true = do not uninstall the driver on exit
#   RESOURCESLICE_TIMEOUT  seconds to wait for ResourceSlices (default 300)

set -uo pipefail

LOCAL_CLUSTER="${LOCAL_CLUSTER:-false}"
HOST_ROOT="${HOST_ROOT:-/host}"
KUBEVIRTCI_REPO="${KUBEVIRTCI_REPO:-https://github.com/kubevirt/kubevirtci.git}"
KUBEVIRTCI_REF="${KUBEVIRTCI_REF:-main}"
HELM_VERSION="${HELM_VERSION:-v3.18.4}"
DRA_DRIVER_CHART="${DRA_DRIVER_CHART:-oci://registry.k8s.io/dra-driver-nvidia/charts/dra-driver-nvidia-gpu}"
DRA_DRIVER_REPO_URL="${DRA_DRIVER_REPO_URL:-}"
DRA_DRIVER_VERSION="${DRA_DRIVER_VERSION:-0.5.1}"
DRA_DRIVER_RELEASE="${DRA_DRIVER_RELEASE:-dra-driver-nvidia-gpu}"
DRA_DRIVER_NAMESPACE="${DRA_DRIVER_NAMESPACE:-dra-driver-nvidia-gpu}"
DRA_DRIVER_HELM_ARGS="${DRA_DRIVER_HELM_ARGS:---set featureGates.PassthroughSupport=true --set featureGates.DeviceMetadata=true}"
DRA_DRIVER_NAME="${DRA_DRIVER_NAME:-gpu.nvidia.com}"
GPU_NODES="${GPU_NODES:-}"
KEEP_DRIVER="${KEEP_DRIVER:-false}"
# true: only inspect the node (LOCAL_CLUSTER) and exit; takes ~1 minute instead
# of building a cluster. Use it to see what driver a node really has.
PREFLIGHT_ONLY="${PREFLIGHT_ONLY:-false}"
GPU_RESOURCES_OVERRIDE="${GPU_RESOURCES_OVERRIDE:-auto}"
RESOURCESLICE_TIMEOUT="${RESOURCESLICE_TIMEOUT:-300}"

ARTIFACTS="${ARTIFACTS:-$(pwd)/_artifacts}"
BIN_DIR="${BIN_DIR:-/tmp/bin}"
WORK_DIR="$(mktemp -d)"
export PATH="${BIN_DIR}:${PATH}"

# What this run changed, so that cleanup only undoes that.
INSTALLED_BY_US=false
CLUSTER_CREATED=false
LABELED_NODES=()

if [[ "${LOCAL_CLUSTER}" == "true" ]]; then
    KUBEVIRTCI_DIR="${KUBEVIRTCI_DIR:-$(cd .. && pwd)/kubevirtci}"

    # These are read by kubevirtci's cluster-up scripts.
    export KUBEVIRT_PROVIDER="${KUBEVIRT_PROVIDER:-kind-1.36}"
    export KUBEVIRT_NUM_NODES="${KUBEVIRT_NUM_NODES:-1}"
    export CLUSTER_NAME="${CLUSTER_NAME:-dra-gpu}"

    # Keep everything kubevirtci generates (kubeconfig, kind binary, kind.yaml)
    # in a known place.
    export KUBEVIRTCI_CONFIG_PATH="${WORK_DIR}/ci-configs"
    PROVIDER_CONFIG_DIR="${KUBEVIRTCI_CONFIG_PATH}/${KUBEVIRT_PROVIDER}"
    NODE="${CLUSTER_NAME}-control-plane"
    mkdir -p "${PROVIDER_CONFIG_DIR}"

    # The only node is a control-plane node: tolerate its taints and run the
    # kubelet plugin there.
    GPU_NODES="${GPU_NODES:-${NODE}}"
    # helm replaces (not merges) list values, so this makes the kubeletPlugin
    # tolerations exactly [{operator: Exists}], i.e. tolerate everything.
    DRA_DRIVER_HELM_ARGS="--set kubeletPlugin.tolerations[0].operator=Exists ${DRA_DRIVER_HELM_ARGS}"
fi

mkdir -p "${ARTIFACTS}/preflight" "${ARTIFACTS}/cluster-info" "${BIN_DIR}"

log() { printf '\n===== %s =====\n' "$*"; }

# run_logged <file> <cmd...>: run a command, keep the output in the artifacts
# and in the job log, never fail the script.
run_logged() {
    local out="$1"
    shift
    echo "+ $*"
    { echo "+ $*"; "$@"; } 2>&1 | tee -a "${out}"
    return 0
}

detect_arch() {
    case "$(uname -m)" in
        x86_64) echo amd64 ;;
        aarch64 | arm64) echo arm64 ;;
        *) uname -m ;;
    esac
}

detect_os() {
    uname -s | tr '[:upper:]' '[:lower:]'
}

###############################################################################
# 1. Tooling
###############################################################################
ensure_tools() {
    local tool
    for tool in kubectl jq curl; do
        command -v "${tool}" >/dev/null 2>&1 || { echo "ERROR: ${tool} is required"; return 1; }
    done

    if ! command -v helm >/dev/null 2>&1; then
        log "Installing helm ${HELM_VERSION}"
        local os arch tmp
        os="$(detect_os)"
        arch="$(detect_arch)"
        tmp="$(mktemp -d)"
        curl -fsSL "https://get.helm.sh/helm-${HELM_VERSION}-${os}-${arch}.tar.gz" |
            tar -xz -C "${tmp}" || return 1
        install -m 0755 "${tmp}/${os}-${arch}/helm" "${BIN_DIR}/helm" || return 1
        rm -rf "${tmp}"
    fi
    helm version --short
    kubectl version --client
}

###############################################################################
# 2. LOCAL_CLUSTER only: GPU node preflight, NVIDIA runtime, cluster
###############################################################################

# What GPU / driver does this node actually have?
host_preflight() {
    log "Preflight: host GPU and driver"
    local out="${ARTIFACTS}/preflight/host.txt"

    run_logged "${out}" uname -a
    run_logged "${out}" cat /proc/driver/nvidia/version
    run_logged "${out}" sh -c 'lsmod | grep -Ei "nvidia|vfio|mdev" || echo "no nvidia/vfio/mdev modules loaded"'
    run_logged "${out}" sh -c 'ls -la /dev/nvidia* /dev/vfio 2>&1 || true'
    if ! command -v lspci >/dev/null 2>&1; then
        dnf install -y pciutils >/dev/null 2>&1 || true
    fi
    run_logged "${out}" sh -c 'lspci -nnk | grep -iA4 nvidia || echo "no NVIDIA PCI device visible"'
    run_logged "${out}" sh -c "ls -la ${HOST_ROOT}/usr/lib64/libnvidia-ml.so* ${HOST_ROOT}/usr/lib/x86_64-linux-gnu/libnvidia-ml.so* ${HOST_ROOT}/usr/lib/aarch64-linux-gnu/libnvidia-ml.so* 2>&1 || true"
    run_logged "${out}" sh -c "ls -la ${HOST_ROOT}/usr/bin/nvidia-smi ${HOST_ROOT}/usr/local/nvidia/bin/nvidia-smi 2>&1 || true"

    # The checks above only cover the usual paths. Prove that HOST_ROOT really
    # is the node root, then search it for NVIDIA userspace anywhere likely.
    run_logged "${out}" sh -c "ls ${HOST_ROOT} ; cat ${HOST_ROOT}/etc/os-release 2>&1 | head -3 || true"
    run_logged "${out}" sh -c "find ${HOST_ROOT}/usr ${HOST_ROOT}/opt ${HOST_ROOT}/run ${HOST_ROOT}/var/lib ${HOST_ROOT}/lib ${HOST_ROOT}/lib64 ${HOST_ROOT}/home ${HOST_ROOT}/root \
        -xdev \( -name 'libnvidia-ml.so*' -o -name 'nvidia-smi' -o -name 'nvidia-vgpud' -o -name 'nvidia-vgpu-mgr' \) 2>/dev/null | head -50 || true"
    run_logged "${out}" sh -c "chroot ${HOST_ROOT} sh -c 'ldconfig -p | grep -i nvidia; rpm -qa | grep -i -E \"nvidia|vgpu\" ; ls /usr/lib/nvidia /usr/local/nvidia /run/nvidia 2>&1' || true"
    run_logged "${out}" sh -c 'ls /proc/driver/nvidia/ /proc/driver/nvidia/gpus 2>&1; cat /proc/driver/nvidia/gpus/*/information 2>&1 || true'

    # The GPU operator runs the (vGPU) driver as a container whose rootfs is
    # mounted at /run/nvidia/driver. It is a separate mount, so the -xdev find
    # above does not see it.
    run_logged "${out}" sh -c "ls ${HOST_ROOT}/run/nvidia/driver ${HOST_ROOT}/run/nvidia/validations 2>&1 | head -40 || true"
    run_logged "${out}" sh -c "find ${HOST_ROOT}/run/nvidia -maxdepth 6 \( -name 'libnvidia-ml.so*' -o -name 'nvidia-smi' \) 2>/dev/null | head -20 || true"
    run_logged "${ARTIFACTS}/preflight/nvidia-smi-driver-root.txt" sh -c "chroot ${HOST_ROOT}/run/nvidia/driver nvidia-smi -L 2>&1; chroot ${HOST_ROOT}/run/nvidia/driver nvidia-smi 2>&1 | head -30 || true"

    # nvidia-smi from the host root, if there is one.
    local smi
    for smi in "${HOST_ROOT}/usr/bin/nvidia-smi" "${HOST_ROOT}/usr/local/nvidia/bin/nvidia-smi"; do
        if [[ -x "${smi}" ]]; then
            run_logged "${ARTIFACTS}/preflight/nvidia-smi.txt" chroot "${HOST_ROOT}" "${smi#"${HOST_ROOT}"}"
            run_logged "${ARTIFACTS}/preflight/nvidia-smi-q.txt" chroot "${HOST_ROOT}" "${smi#"${HOST_ROOT}"}" -q
            break
        fi
    done
}

install_nvidia_container_toolkit() {
    log "Installing nvidia-container-toolkit"
    curl -fsSL https://nvidia.github.io/libnvidia-container/stable/rpm/nvidia-container-toolkit.repo \
        -o /etc/yum.repos.d/nvidia-container-toolkit.repo || return 1
    dnf install -y nvidia-container-toolkit || return 1
    nvidia-ctk --version
}

# Make podman use the NVIDIA runtime so that kind node containers started with
# the "accept-nvidia-visible-devices-as-volume-mounts" convention get the driver
# libraries and /dev/nvidia* injected. This mirrors the upstream kind demo
# (demo/clusters/kind in NVIDIA/k8s-dra-driver-gpu), adapted from docker to
# podman. The driver libraries live on the *host*, hence root=${HOST_ROOT}.
# Where on the node (relative to its root) is the driver userspace? "" when it
# is installed on the host itself, /run/nvidia/driver when the GPU operator runs
# the (vGPU) driver as a container, which is the case on the CoreOS GPU nodes:
# the libraries then live in that container's rootfs, mounted at that path.
detect_host_driver_subpath() {
    local sub f
    for sub in "" /run/nvidia/driver; do
        for f in "${HOST_ROOT}${sub}"/usr/lib64/libnvidia-ml.so.1 "${HOST_ROOT}${sub}"/usr/lib/*/libnvidia-ml.so.1; do
            if [[ -e "${f}" ]]; then
                echo "${sub}"
                return 0
            fi
        done
    done
    echo ""
}

configure_podman_nvidia_runtime() {
    log "Configuring podman to use the NVIDIA container runtime"
    local cfg=/etc/nvidia-container-runtime/config.toml
    local driver_subpath
    driver_subpath="$(detect_host_driver_subpath)"
    echo "NVIDIA driver userspace found at: '${HOST_ROOT}${driver_subpath}'"

    mkdir -p "$(dirname "${cfg}")"
    cat >"${cfg}" <<EOF
accept-nvidia-visible-devices-as-volume-mounts = true

[nvidia-container-cli]
# The driver userspace libraries live on the node, not in this container.
root = "${HOST_ROOT}${driver_subpath}"
# We are already inside a privileged pod; do not touch device cgroups.
no-cgroups = true

[nvidia-container-runtime]
mode = "legacy"
runtimes = ["crun", "runc"]
EOF

    mkdir -p /etc/containers/containers.conf.d
    cat >/etc/containers/containers.conf.d/98-nvidia.conf <<'EOF'
[engine]
runtime = "nvidia"

[engine.runtimes]
nvidia = ["/usr/bin/nvidia-container-runtime"]
EOF

    tee "${ARTIFACTS}/preflight/nvidia-container-runtime-config.toml" <"${cfg}"

    # The last run showed the kind node container using crun, i.e. the drop-in
    # above did not take effect (something with higher precedence wins). Force it
    # via CONTAINERS_CONF_OVERRIDE, which is read last, and verify what podman
    # will really use by default (kind and kubevirtci call plain "podman").
    export CONTAINERS_CONF_OVERRIDE=/etc/containers/containers.conf.d/98-nvidia.conf
    {
        echo "default OCI runtime: $(podman info --format '{{.Host.OCIRuntime.Name}}' 2>&1)"
        echo "CONTAINERS_CONF=${CONTAINERS_CONF:-<unset>} CONTAINERS_CONF_OVERRIDE=${CONTAINERS_CONF_OVERRIDE}"
        ls -la /etc/containers/containers.conf.d/ "${HOME}/.config/containers/" 2>&1 || true
    } | tee "${ARTIFACTS}/preflight/podman-runtime.txt"

    # Smoke test: does a plain container get the GPU?
    log "Smoke test: GPU visible inside a podman container?"
    local smoke="${ARTIFACTS}/preflight/podman-gpu-smoke.txt"
    echo "+ podman run --rm --runtime nvidia ... (smoke test)"
    if ! podman run --rm --runtime nvidia \
        -v /dev/null:/var/run/nvidia-container-devices/all \
        registry.fedoraproject.org/fedora-minimal:latest \
        sh -c 'ls -la /dev/nvidia* ; ls /usr/lib64/libnvidia-ml* 2>&1 || true' 2>&1 | tee -a "${smoke}"; then
        # With a failing hook every "podman run" would fail, including the kind
        # node (seen as "container create failed (no logs from conmon)"). The DRA
        # kubelet plugin does not need the injection: the kind node is
        # privileged (all /dev/nvidia*) and gets the host root at /host.
        echo "WARN: the NVIDIA runtime does not work here; keeping the default OCI runtime for the kind node"
        rm -f /etc/containers/containers.conf.d/98-nvidia.conf
        unset CONTAINERS_CONF_OVERRIDE
        echo "default OCI runtime now: $(podman info --format '{{.Host.OCIRuntime.Name}}' 2>&1)" | tee -a "${ARTIFACTS}/preflight/podman-runtime.txt"
    fi
}

ensure_kubevirtci() {
    if [[ -f "${KUBEVIRTCI_DIR}/cluster-up/up.sh" ]]; then
        echo "Using kubevirtci at ${KUBEVIRTCI_DIR}"
        return 0
    fi
    log "Cloning kubevirtci (${KUBEVIRTCI_REF}) into ${KUBEVIRTCI_DIR}"
    git clone --depth 1 --branch "${KUBEVIRTCI_REF}" "${KUBEVIRTCI_REPO}" "${KUBEVIRTCI_DIR}"
}

# The kind providers have no GPU support. With
# accept-nvidia-visible-devices-as-volume-mounts the NVIDIA runtime treats the
# /var/run/nvidia-container-devices/all mount as "give this container all
# GPUs". The provider generates its kind.yaml at runtime (up() copies the shared
# manifest and appends to it), so hook into up(): right after it calls
# _add_extra_mounts (which appends the node's `extraMounts:` list) append one
# more entry to that list. The control-plane node is the only node when
# KUBEVIRT_NUM_NODES=1.
patch_kind_provider() {
    local provider="${KUBEVIRTCI_DIR}/cluster-up/cluster/${KUBEVIRT_PROVIDER}/provider.sh"
    log "Patching ${provider} to mount the NVIDIA devices into the kind node"

    awk '{ print } /^  _add_extra_mounts$/ { print "  _add_nvidia_mount" }' "${provider}" >"${provider}.new" &&
        mv "${provider}.new" "${provider}" || return 1
    cat >>"${provider}" <<'EOF'

function _add_nvidia_mount() {
    cat <<EOT >>"${KUBEVIRTCI_CONFIG_PATH}/${KUBEVIRT_PROVIDER}/kind.yaml"
  - containerPath: /var/run/nvidia-container-devices/all
    hostPath: /dev/null
  - containerPath: /host
    hostPath: __HOST_ROOT__
    readOnly: true
EOT
}
EOF
    # The heredoc above is quoted (the provider expands its own variables); fill
    # in our host root, i.e. the node root fs as mounted into this job pod.
    sed "s#__HOST_ROOT__#${HOST_ROOT}#" "${provider}" >"${provider}.new" &&
        mv "${provider}.new" "${provider}" || return 1

    # Expect exactly two lines mentioning it: the call in up() and the definition.
    if [[ "$(grep -c '_add_nvidia_mount' "${provider}")" -ne 2 ]]; then
        echo "ERROR: ${KUBEVIRT_PROVIDER}/provider.sh does not call _add_extra_mounts from up() as expected:"
        cat "${provider}"
        return 1
    fi
    sed -n '/^function up()/,/^}/p' "${provider}"
}

export_kind_logs() {
    local kind_bin="${PROVIDER_CONFIG_DIR}/.kind"
    [[ -x "${kind_bin}" ]] || return 0
    KIND_EXPERIMENTAL_PROVIDER=podman "${kind_bin}" export logs "${ARTIFACTS}/cluster-info/kind" \
        --name "${CLUSTER_NAME}" 2>&1 | tail -5
}

create_local_cluster() {
    log "make cluster-up (KUBEVIRT_PROVIDER=${KUBEVIRT_PROVIDER}, CLUSTER_NAME=${CLUSTER_NAME})"
    CLUSTER_CREATED=true
    ( cd "${KUBEVIRTCI_DIR}" && make cluster-up ) || return 1

    export KUBECONFIG="${PROVIDER_CONFIG_DIR}/.kubeconfig"

    log "GPU inside the kind node?"
    run_logged "${ARTIFACTS}/preflight/kind-node-gpu.txt" \
        podman exec "${NODE}" sh -c 'ls -la /dev/nvidia* 2>&1; ls /usr/lib/*/libnvidia-ml.so* /usr/lib64/libnvidia-ml.so* 2>&1 || true'
}

###############################################################################
# 3. Preflight: what does the cluster look like before we touch it?
###############################################################################
cluster_preflight() {
    log "Preflight: cluster"
    local out="${ARTIFACTS}/preflight/cluster.txt"

    run_logged "${out}" kubectl version
    run_logged "${out}" kubectl get --raw '/livez?verbose'
    run_logged "${out}" kubectl api-resources --api-group=resource.k8s.io
    run_logged "${out}" kubectl api-versions
    run_logged "${out}" kubectl get nodes -o wide --show-labels

    # Which nodes look like GPU nodes and with which labels/resources?
    kubectl get nodes -o json |
        jq -r '.items[] | select(
                (.status.allocatable["nvidia.com/gpu"] != null) or
                (.metadata.labels | to_entries | map(.key) | any(startswith("nvidia.com/") or . == "feature.node.kubernetes.io/pci-10de.present"))
            ) | "\(.metadata.name)\n  allocatable: \(.status.allocatable | with_entries(select(.key | startswith("nvidia.com/"))) | tostring)\n  labels: \(.metadata.labels | with_entries(select(.key | startswith("nvidia.com/") or startswith("feature.node.kubernetes.io/pci-10de"))) | tostring)"' \
        2>&1 | tee -a "${ARTIFACTS}/preflight/gpu-nodes.txt"

    # Anything NVIDIA related that is already running (GPU operator, device
    # plugin, an earlier DRA driver install, ...). The classic device plugin and
    # the DRA driver both hand out the same GPUs, so make that visible.
    run_logged "${ARTIFACTS}/preflight/existing-nvidia.txt" \
        sh -c 'kubectl get ds,deploy -A 2>&1 | grep -i -E "NAMESPACE|nvidia|gpu" || echo "no nvidia/gpu workloads found"'
    run_logged "${ARTIFACTS}/preflight/existing-nvidia.txt" kubectl get deviceclasses
    run_logged "${ARTIFACTS}/preflight/existing-resourceslices.txt" kubectl get resourceslices -o wide
    run_logged "${ARTIFACTS}/preflight/existing-nvidia.txt" helm list -A

    kubectl get --raw /livez >/dev/null 2>&1 || { echo "ERROR: cluster is not reachable/healthy"; return 1; }
    kubectl api-resources --api-group=resource.k8s.io -o name | grep -q '^resourceslices' ||
        { echo "ERROR: the cluster does not serve resource.k8s.io/resourceslices (DRA not enabled?)"; return 1; }
}

###############################################################################
# 4. nvidia-dra-driver-gpu
###############################################################################
label_gpu_nodes() {
    [[ -n "${GPU_NODES}" ]] || return 0
    log "Labelling GPU nodes: ${GPU_NODES}"
    local node
    for node in ${GPU_NODES}; do
        # Only record nodes that did not already have the label.
        if [[ -z "$(kubectl get node "${node}" -o jsonpath='{.metadata.labels.nvidia\.com/gpu\.present}')" ]]; then
            kubectl label node "${node}" nvidia.com/gpu.present=true && LABELED_NODES+=("${node}")
        fi
    done
}

# Is the classic NVIDIA device plugin (or anything else advertising
# nvidia.com/gpu) active in the cluster? The chart refuses to enable GPU
# resources next to it because both would hand out the same GPUs.
device_plugin_present() {
    if kubectl get nodes -o json |
        jq -e '[.items[].status.allocatable["nvidia.com/gpu"] // empty] | length > 0' >/dev/null; then
        echo "a node advertises nvidia.com/gpu (device plugin)"
        return 0
    fi
    if kubectl get ds -A -o json |
        jq -e '[.items[].metadata.name | select(test("nvidia.*device-plugin"))] | length > 0' >/dev/null; then
        echo "an nvidia device plugin DaemonSet exists"
        return 0
    fi
    return 1
}

# The chart requires gpuResourcesEnabledOverride=true to deploy with
# resources.gpus.enabled=true, as an acknowledgement that the device plugin is
# not running on the same nodes. auto = only acknowledge it if we can see no
# device plugin in the cluster.
gpu_resources_override_args() {
    local why
    case "${GPU_RESOURCES_OVERRIDE}" in
        true)
            echo "--set gpuResourcesEnabledOverride=true"
            ;;
        false) ;;
        *)
            if why="$(device_plugin_present)"; then
                echo "NOTE: not setting gpuResourcesEnabledOverride: ${why}" >&2
            else
                echo "No NVIDIA device plugin found, setting gpuResourcesEnabledOverride=true" >&2
                echo "--set gpuResourcesEnabledOverride=true"
            fi
            ;;
    esac
}

# Where, as seen from the kind node, is the NVIDIA driver userspace (NVML)?
# DRA_DRIVER_ROOT overrides. Otherwise (LOCAL_CLUSTER only) look at the node's
# own root and at the host root mounted at /host, and use the first that has
# libnvidia-ml; default to "/".
detect_driver_root() {
    if [[ -n "${DRA_DRIVER_ROOT:-}" ]]; then
        echo "${DRA_DRIVER_ROOT}"
        return 0
    fi
    if [[ "${LOCAL_CLUSTER}" != "true" ]]; then
        echo "/"
        return 0
    fi
    local root
    for root in "" /host /host/run/nvidia/driver; do
        # Succeeds if any of the globs matches an existing file.
        if podman exec "${NODE}" sh -c "for f in ${root}/usr/lib64/libnvidia-ml.so.1 ${root}/usr/lib/*/libnvidia-ml.so.1 ${root}/usr/local/nvidia/lib64/libnvidia-ml.so.1; do [ -e \"\$f\" ] && echo \"found \$f\" >&2 && exit 0; done; exit 1"; then
            echo "${root:-/}"
            return 0
        fi
        echo "no libnvidia-ml under '${root:-/}' in ${NODE}" >&2
    done
    echo "/"
}

install_driver() {
    log "Installing nvidia-dra-driver-gpu"

    if helm status "${DRA_DRIVER_RELEASE}" -n "${DRA_DRIVER_NAMESPACE}" >/dev/null 2>&1; then
        echo "Helm release ${DRA_DRIVER_RELEASE} already exists in ${DRA_DRIVER_NAMESPACE}; not touching it."
        return 0
    fi

    # OCI charts need no repo; a classic chart reference like nvidia/<chart> does.
    if [[ "${DRA_DRIVER_CHART}" != oci://* && -n "${DRA_DRIVER_REPO_URL}" ]]; then
        helm repo add "${DRA_DRIVER_CHART%%/*}" "${DRA_DRIVER_REPO_URL}" || return 1
        helm repo update
    fi

    local version_flag=()
    [[ -n "${DRA_DRIVER_VERSION}" ]] && version_flag=(--version "${DRA_DRIVER_VERSION}")

    local override_args driver_root
    override_args="$(gpu_resources_override_args)"
    driver_root="$(detect_driver_root)"
    echo "Using nvidiaDriverRoot=${driver_root}"

    INSTALLED_BY_US=true
    # nvidiaDriverRoot is a path as seen from the kind node. "/" works when the
    # NVIDIA runtime injected the driver libraries into the node's root fs;
    # "/host" is the node's own root fs, mounted in by patch_kind_provider.
    # DRA_DRIVER_HELM_ARGS and override_args are split on whitespace on purpose;
    # keep the shell from also globbing things like `tolerations[0]`.
    set -f
    # shellcheck disable=SC2086
    helm upgrade --install "${DRA_DRIVER_RELEASE}" "${DRA_DRIVER_CHART}" \
        "${version_flag[@]}" \
        --namespace "${DRA_DRIVER_NAMESPACE}" --create-namespace \
        --set "nvidiaDriverRoot=${driver_root}" \
        --set resources.gpus.enabled=true \
        ${override_args} \
        ${DRA_DRIVER_HELM_ARGS} \
        --wait --timeout 5m
    local rc=$?
    set +f

    kubectl -n "${DRA_DRIVER_NAMESPACE}" get pods -o wide
    return ${rc}
}

###############################################################################
# 5. Collect what we came for
###############################################################################
wait_for_resourceslices() {
    log "Waiting up to ${RESOURCESLICE_TIMEOUT}s for ResourceSlices from ${DRA_DRIVER_NAME}"
    local deadline=$((SECONDS + RESOURCESLICE_TIMEOUT))
    while ((SECONDS < deadline)); do
        local n
        n="$(kubectl get resourceslices -o json 2>/dev/null |
            jq --arg d "${DRA_DRIVER_NAME}" '[.items[] | select(.spec.driver == $d)] | length')"
        if [[ "${n:-0}" -gt 0 ]]; then
            echo "Found ${n} ResourceSlice(s) for ${DRA_DRIVER_NAME}"
            return 0
        fi
        sleep 5
    done
    echo "No ResourceSlice for ${DRA_DRIVER_NAME} appeared"
    return 1
}

collect() {
    log "Collecting artifacts"

    kubectl get resourceslices -o yaml >"${ARTIFACTS}/resourceslices.yaml" 2>&1
    kubectl get resourceslices -o json >"${ARTIFACTS}/resourceslices.json" 2>&1
    kubectl get deviceclasses -o yaml >"${ARTIFACTS}/deviceclasses.yaml" 2>&1

    # Human friendly summary: one block per device.
    jq -r '
        .items[]? |
        "driver=\(.spec.driver) node=\(.spec.nodeName // "-") pool=\(.spec.pool.name) generation=\(.spec.pool.generation) slices=\(.spec.pool.resourceSliceCount)",
        (.spec.sharedCounters[]? | "  sharedCounterSet \(.name): \(.counters | keys | join(","))"),
        (.spec.devices[]? |
            "  device \(.name)",
            (.attributes // {} | to_entries[] | "    attr \(.key) = \(.value | tostring)"),
            (.capacity // {} | to_entries[] | "    capacity \(.key) = \(.value.value)")
        )' "${ARTIFACTS}/resourceslices.json" >"${ARTIFACTS}/resourceslices.txt" 2>&1

    log "ResourceSlices"
    cat "${ARTIFACTS}/resourceslices.yaml"
    log "ResourceSlice summary"
    cat "${ARTIFACTS}/resourceslices.txt"
    log "DeviceClasses"
    kubectl get deviceclasses

    kubectl get pods -A -o wide >"${ARTIFACTS}/cluster-info/pods.txt" 2>&1
    kubectl -n "${DRA_DRIVER_NAMESPACE}" describe pods >"${ARTIFACTS}/cluster-info/driver-pods-describe.txt" 2>&1
    kubectl -n "${DRA_DRIVER_NAMESPACE}" get events --sort-by=.lastTimestamp >"${ARTIFACTS}/cluster-info/driver-events.txt" 2>&1
    local pod
    for pod in $(kubectl -n "${DRA_DRIVER_NAMESPACE}" get pods -o name 2>/dev/null); do
        kubectl -n "${DRA_DRIVER_NAMESPACE}" logs "${pod}" --all-containers --tail=-1 \
            >"${ARTIFACTS}/cluster-info/${pod#pod/}.log" 2>&1
    done
    if [[ "${LOCAL_CLUSTER}" == "true" ]]; then
        export_kind_logs
    fi
}

# Undo only what this run did.
# shellcheck disable=SC2317 # invoked via trap
cleanup() {
    log "Cleanup"
    if [[ "${CLUSTER_CREATED}" == "true" ]]; then
        # The whole cluster goes away, no need to uninstall anything in it.
        ( cd "${KUBEVIRTCI_DIR}" && make cluster-down ) 2>&1 || true
        return 0
    fi

    if [[ "${INSTALLED_BY_US}" == "true" && "${KEEP_DRIVER}" != "true" ]]; then
        helm uninstall "${DRA_DRIVER_RELEASE}" -n "${DRA_DRIVER_NAMESPACE}" --wait 2>&1 || true
        kubectl delete namespace "${DRA_DRIVER_NAMESPACE}" --ignore-not-found --wait=false 2>&1 || true
    else
        echo "Leaving the driver release in place (installed by us: ${INSTALLED_BY_US}, KEEP_DRIVER=${KEEP_DRIVER})"
    fi
    local node
    for node in "${LABELED_NODES[@]:-}"; do
        if [[ -n "${node}" ]]; then
            kubectl label node "${node}" nvidia.com/gpu.present- 2>&1 || true
        fi
    done
}
trap cleanup EXIT

main() {
    local rc=0

    if [[ "${LOCAL_CLUSTER}" == "true" ]]; then
        host_preflight
        if [[ "${PREFLIGHT_ONLY}" == "true" ]]; then
            echo "PREFLIGHT_ONLY=true: node inspection done, see ${ARTIFACTS}/preflight/host.txt"
            exit 0
        fi
        install_nvidia_container_toolkit || { echo "ERROR: nvidia-container-toolkit install failed"; exit 1; }
        configure_podman_nvidia_runtime || echo "WARN: runtime configuration reported errors"
        ensure_kubevirtci || { echo "ERROR: could not get kubevirtci"; exit 1; }
        patch_kind_provider || { echo "ERROR: could not patch the kubevirtci provider"; exit 1; }
    fi

    ensure_tools || { echo "ERROR: missing tools"; exit 1; }

    if [[ "${LOCAL_CLUSTER}" == "true" ]]; then
        create_local_cluster || {
            echo "ERROR: make cluster-up failed"
            export_kind_logs
            exit 1
        }
    fi

    cluster_preflight || { echo "ERROR: preflight failed, not touching the cluster"; exit 1; }
    label_gpu_nodes
    install_driver || echo "WARN: driver installation did not finish cleanly"
    wait_for_resourceslices || rc=1
    collect

    exit ${rc}
}

main "$@"
