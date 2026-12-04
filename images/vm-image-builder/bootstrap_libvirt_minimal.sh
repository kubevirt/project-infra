#!/usr/bin/env bash
set -euo pipefail

# Set qemu.conf key to a value, whether commented, uncommented, or missing.
set_qemu_conf_value() {
    local key="${1:?}"
    local value="${2:?}"
    local file="/etc/libvirt/qemu.conf"
    local pattern="^[[:space:]]*#?[[:space:]]*${key}[[:space:]]*="

    if grep -Eq "${pattern}" "${file}"; then
        sed -Ei "s|${pattern}.*|${key} = ${value}|" "${file}"
    else
        printf "%s = %s\n" "${key}" "${value}" >> "${file}"
    fi
}

mkdir -p /run/libvirt /var/lib/libvirt/dnsmasq

# Required container-specific libvirt settings.
set_qemu_conf_value "user" '"root"'
set_qemu_conf_value "group" '"root"'
set_qemu_conf_value "security_driver" '"none"'
set_qemu_conf_value "dynamic_ownership" "0"
set_qemu_conf_value "remember_owner" "0"

# Start required daemons in the container. All of them are provided by the
# libvirt packages installed in the vm-image-builder image
# (virtproxyd comes from libvirt-daemon-proxy, which libvirt-daemon requires),
# so a missing binary is treated as a hard error.
for daemon in virtlogd virtlockd virtnetworkd virtproxyd virtstoraged virtqemud; do
    if ! command -v "${daemon}" >/dev/null 2>&1; then
        echo "ERROR: required libvirt daemon '${daemon}' not found" >&2
        exit 1
    fi
    if ! pgrep -x "${daemon}" >/dev/null 2>&1; then
        "${daemon}" -d
    fi
done

export LIBVIRT_DEFAULT_URI=qemu:///system
virsh net-start default >/dev/null 2>&1 || true
virsh net-autostart default >/dev/null 2>&1 || true

# Do not report success unless the endpoint we advertise is actually usable.
connected=false
for _ in {1..10}; do
    if virsh -c qemu:///system version >/dev/null 2>&1; then
        connected=true
        break
    fi
    sleep 1
done
if [ "${connected}" != true ]; then
    echo "ERROR: unable to connect to qemu:///system after starting libvirt daemons" >&2
    exit 1
fi

echo "Libvirt bootstrap completed."
echo "Use 'export LIBVIRT_DEFAULT_URI=qemu:///system' in your shell if needed."
