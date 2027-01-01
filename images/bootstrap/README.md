Bootstrap image
===============

KubeVirt CI general purpose image for prow jobs.

**Note: this image doesn't have `golang` builtin, use the golang image in this case.**

Execution modes
---------------

The image supports both rootful and rootless execution, dispatched by
`runner.sh` based on the effective uid of the container:

* **Rootful** (default): the image has no `USER` directive, so containers run
  as root and `runner-rootful.sh` starts the rootful podman service. This is
  the long-standing behavior and is unchanged.
* **Rootless**: jobs set `runAsUser`/`runAsGroup` to the image's unprivileged
  `kubevirtci` user (uid/gid 1000) and `runner-rootless.sh` starts the podman
  service as that user, so kubevirtci's nested node containers are created
  inside user namespaces instead of as real root.

Rootless mode
-------------

What makes rootless mode work:

* The `kubevirtci` user (uid/gid 1000, `wheel` group) plus nested-safe
  subuid/subgid ranges (`1000:1:999` + `1000:1001:64535`, mirroring
  `quay.io/podman/stable`) and file capabilities (not the setuid bit) on
  `newuidmap`/`newgidmap`, so nested user namespaces can be created from the
  unprivileged user.
* `podman/containers.rootless.conf.d/`: podman 6 reads this drop-in only when
  running rootless. It clears `default_sysctls` (podman #13194: the outer
  `/proc/sys` is read-only inside a container, so crun fails applying them)
  and switches the default log driver to `k8s-file` (there is no journald
  socket inside the container, so the default driver would silently discard
  all nested container logs). Unlike the rootful drop-in it deliberately does
  **not** set `userns="host"`: nested containers must each get their own user
  namespace for rootless to work.
* `runner-rootless.sh` exports `KUBEVIRTCI_PODMAN_SOCKET` and `CONTAINER_HOST`
  pointing at the rootless service socket; kubevirtci's cluster-up then drives
  the nested containers through that socket.
* CA trust: non-root cannot write to `/etc/pki` or run `update-ca-trust`, so
  the runner installs `CA_CERT_FILE` into a user-writable directory (hashed
  with `openssl rehash`) and exports `SSL_CERT_DIR` — the system certificate
  directory plus that one — before starting the service. This covers
  OpenSSL-based tools (curl, git, wget); note that containers/image ignores
  `SSL_CERT_DIR`, so registry pulls (and thus a TLS-intercepting registry
  mirror) do not pick the job CA up this way — that needs a `certs.d`-based
  mechanism (future work).

Running a rootless job requires an unprivileged pod plus the devices the
nested clusters need:

* `/dev/fuse` and `/dev/net/tun`, granted via the
  `io.kubernetes.cri-o.Devices` annotation (CRI-O allows both by default on
  OpenShift nodes). `/dev/fuse` is needed by the podman service itself:
  rootless nested containers use `fuse-overlayfs`, whose mount process runs
  in the service's context and must open `/dev/fuse`.
* `/dev/kvm` for VM tests (not in CRI-O's default allowlist; needs a cluster
  `allowed_devices` addition or a device plugin).
* An **unmasked `/proc`**: kubelet/CRI-O mask paths under `/proc` by default,
  and the kernel refuses to mount a fresh procfs from an unprivileged user
  namespace on top of a masked procfs ("VFS: mount too revealing" → `EPERM`),
  which makes nested container startup fail even though the rootless service
  itself comes up. Grant the container `securityContext.procMount: Unmasked`
  together with pod-level `hostUsers: false` (the API requires `hostUsers:
  false` for `Unmasked`; user namespaces are GA since k8s 1.36 and CRI-O has
  supported both since 1.25).

Docker debug logs
-----------------

To enable docker debug logs, add this to the prowjob container configuration

```yaml
env:
...
- name: DOCKER_DEBUG
  value: "true"
```
