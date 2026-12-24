# Cluster-only teardown

The manually dispatched **Cluster-only teardown** workflow removes the current
`dev` cluster's VMs, OS disks, image, bootstrap record and PKI, then removes
any legacy Cilium platform stack from Pulumi state without connecting to Kubernetes.
**Etcd and all data on the node disks are destroyed.** Verify backups first.

The router, its identity, shared network, node NICs, resource group, load
balancer, public IP, state storage and keys remain and may incur charges.
Azure bootstrap subnet, identity, storage, markers and scoped role
assignments also remain in the shared infrastructure stack.
Encrypted historical state versions and backups can still contain old
credentials. The next cluster receives new PKI and uses Flannel.

## Prerequisites

- Coordinate local Pulumi and Azure operations: GitHub serializes this
  workflow with normal deployment, but cannot lock out other operators.
- Review the protected `lab` environment's reviewers. The deployment
  identity needs the existing Talos permissions, VM/image read and delete
  permissions, **Storage Blob Data Contributor** on the `platform` state
  container, and **Key Vault Crypto User** on the `platform` key. An Azure
  administrator must grant and verify these roles; no direct platform
  blob-data assignment was found for the deployment identity during inspection.

## Delete

On `main`, manually run **Cluster-only teardown**, enter `DELETE CLUSTER`,
and approve the protected environment. The workflow checks the live NIC and
disk deletion settings and that the platform state matches the cluster. It
suspends automatic deployment, unprotects only the bootstrap and PKI records,
and applies a narrowly targeted, verified Pulumi plan. After the node VMs and
disks disappear, it unprotects and removes the matching Cilium state.

The deployment suspension remains in place. If the run fails or is interrupted,
do not simply retry or remove the marker: inspect the Pulumi checkpoints and
Azure resources with a trusted operator first. The workflow may have left
some records unprotected or already removed. Local Pulumi and Azure operations
do not consult the marker.

## Recreate

**The proposed creation path is not ready to use:** it has not been verified
end to end.

Re-creation is not a restore. Complete the one-time
[Azure-side bootstrap setup](azure-bootstrap-design.md), including the
protected environment configuration and scoped role assignments, before
running **Deploy foundation**. Preserve its subnet, identity, storage and
bootstrap markers between cycles. Markers are keyed to each cluster's CA.

On `main`, manually run **Deploy foundation** and approve `lab`. When the
cluster is suspended, a manual run first verifies the previous Talos state,
node VMs and disks, and platform stack are gone, then creates
fresh PKI and nodes and bootstraps etcd from within Azure. Talos installs
Flannel and kube-proxy from its machine configuration.
It reads the shared infrastructure outputs without updating the router or
shared stacks. The suspension is removed only after the deployment succeeds
and only if its version has not changed. This does not verify cluster health;
verify nodes, DNS, Service routing and cross-node pod connectivity separately.
No repository edits
are needed for subsequent teardown/create cycles.

If creation fails, keep the suspension marker and inspect the deployment,
Pulumi state, Azure resources and bootstrap markers with a trusted operator
before retrying. Bootstrap can have an uncertain outcome, and a partially
created cluster may require deliberate recovery. Do not remove markers or
rerun bootstrap as a shortcut. Local Pulumi and Azure operations do not
consult the suspension marker. A push-triggered deployment remains blocked
while suspended; a manually dispatched deployment attempts recreation.

Azure-side bootstrap without NAT remains experimental. The complete
teardown/recreation sequence has **not** been tested against a disposable
Azure cluster; do not rely on it as a disaster recovery runbook.
