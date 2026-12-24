# Legacy Cilium platform stack

The current Talos configuration uses Flannel and kube-proxy. Do not apply
this legacy stack to a Flannel cluster: changing CNIs requires a separately
planned migration or cluster recreation.

The optional `infra/platform` stack manages the Cilium 1.20.6 Helm release
with the Pulumi Kubernetes provider. It uses Kubernetes host-scope IPAM,
KubePrism at `localhost:7445`, kube-proxy replacement, the Talos cgroup
mount and legacy host routing for Talos DNS. Hubble is disabled.

The stack was applied to the reference cluster on 2026-12-23; Cilium, DNS,
Service routing and cross-node pod connectivity were verified. It does not
create nodes, bootstrap etcd, configure the
Tailscale Operator or provide private connectivity to the runner. The existing
GitHub deployment workflow does not run this stack.

## Prerequisites

- A bootstrapped Talos control plane configured with CNI `none` and
  kube-proxy disabled, plus a working private route to its Kubernetes API.
- A trusted operator with a protected kubeconfig. Never commit it, print it
  in CI logs, pass it on a command line, or upload it as an artifact.
- A separate `platform` Azure Blob state container and Key Vault key; grant
  the operator Blob Data Contributor on that container and Key Vault Crypto
  User on that key. Verify state access and recovery first.
- A compatible Kubernetes version. Cilium 1.20.6 documents end-to-end testing
  for Kubernetes 1.33 through 1.36; do not assume newer versions are supported.
- Review the Helm chart, network ranges, resource usage and expected costs.
  The reference deployment uses Talos 1.15 and a prerelease provider; validate
  support and lifecycle behavior before changing either.

After these prerequisites are met, initialize the stack in the protected
backend using its dedicated Key Vault secrets provider. Follow the backend
procedure in [bootstrap](bootstrap.md); do not use a plaintext provider.
From `infra/platform`, set the kubeconfig through standard input and explicitly
enable the stack:

```sh
pulumi config set --secret lab:kubeconfig < /path/to/protected/kubeconfig
pulumi config set lab:approvedToProvision true
pulumi preview --suppress-outputs
```

Review the preview before applying. The stack refuses a kubeconfig that is not
stored as a Pulumi secret. The release is protected against accidental
deletion; intentionally removing it requires unprotecting it first and will
disrupt cluster networking. Pulumi state and the Helm release remain sensitive
even though the kubeconfig is encrypted as a secret.

After installation, verify Cilium health, node readiness, DNS, Service
routing, pod-to-pod traffic across nodes and the absence of public management
endpoints. Do not remove the temporary router until authenticated private
access through the Tailscale Operator and its authorization rules is tested.
