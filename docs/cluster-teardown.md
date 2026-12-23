# Cluster-only teardown

The manually dispatched **Cluster-only teardown** workflow removes the current
`dev` cluster's VMs, OS disks, image, bootstrap record and PKI, then removes
the Cilium platform stack from Pulumi state without connecting to Kubernetes.
**Etcd and all data on the node disks are destroyed.** Verify backups first.

The router, its identity, shared network, node NICs, resource group, load
balancer, public IP, state storage and keys remain and may incur charges.
Encrypted historical state versions and backups can still contain old
credentials. The next cluster receives new PKI and needs Cilium reinstalled.

## Prerequisites

- Coordinate local Pulumi and Azure operations: GitHub serializes this
  workflow with normal deployment, but cannot lock out other operators.
- Review the protected `bootstrap` environment's reviewers. The deployment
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

Re-creation is not a restore. Provision and verify the
[Azure-side bootstrap prerequisites](azure-bootstrap-design.md), update the
protected Talos configuration to enable nodes and bootstrap with
`lab:bootstrapMode: azure`, and verify the old cluster and platform state are
gone. The current provider-bootstrap configuration cannot bootstrap a new
private cluster from the GitHub runner. Retain the old Azure bootstrap markers:
they are keyed to the old CA.

Once ready, a trusted operator can remove the deployment suspension:

```sh
az storage blob delete --auth-mode login \
  --account-name "$AZURE_STORAGE_ACCOUNT" --container-name talos \
  --name lifecycle/dev/cluster-teardown-suspended
```

Normal deployment can then create fresh PKI and nodes; reinstall
[Cilium](cilium.md) after bootstrap. A queued deployment may begin immediately
after removing the marker. Restrict and audit access to it.

Azure-side bootstrap without NAT remains experimental. The complete
teardown/recreation sequence has **not** been tested against a disposable
Azure cluster; do not rely on it as a disaster recovery runbook.
