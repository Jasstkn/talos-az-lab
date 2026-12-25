# Cluster lifecycle

The **Cluster-only teardown** workflow deletes the `dev` cluster's VMs, OS
disks, image, bootstrap record, and PKI, and removes matching legacy platform
state. **Etcd and all data on node disks are destroyed.** A new
cluster is not a restore; verify independent backups first.

The router and its identity, shared network, node NICs, resource group, load
balancer, public IP, state storage, keys, Azure bootstrap subnet, identity,
storage, markers, and role assignments remain. Retained resources can incur
charges. Historical state versions and backups can contain old credentials.

## Prerequisites

- Coordinate local Pulumi and Azure operations with the workflow. GitHub
  serializes its deployment and teardown workflows, not other operators.
- Review the `lab` environment protections and the scope of deletion.
- Ensure the deployment identity has Talos access, VM and image read/delete
  permissions, **Storage Blob Data Contributor** on the `platform` state
  container, and **Key Vault Crypto User** on the `platform` key.

## Delete

On `main`, run **Cluster-only teardown**, enter `DELETE CLUSTER`, and approve
the protected environment. The workflow suspends deployment, checks live
resource deletion settings and platform state, then applies a narrowly
targeted Pulumi plan. It removes the remaining matching platform state after
the node VMs and disks disappear.

If teardown fails or is interrupted, inspect Azure resources and Pulumi
checkpoints before retrying. Some resources may already have been deleted or
unprotected. Do not remove the suspension marker as a shortcut.

## Recreate

Complete the one-time [Azure bootstrap setup](azure-bootstrap-design.md) and
preserve its shared resources and markers. On `main`, manually run
**Deploy foundation** and approve `lab`.

While suspended, a manual deployment checks that prior Talos resources, node
VMs and disks, and platform state are absent. It reads shared infrastructure
outputs, creates fresh PKI and nodes, and bootstraps etcd in Azure. The
workflow clears the suspension only after deployment succeeds and the marker
version still matches. Push-triggered deployment remains blocked while
suspended; local Pulumi and Azure operations do not consult the marker.

After deployment, use [cluster access](cluster-access.md) to check nodes,
Flannel, DNS, Service routing, and cross-node pod connectivity. If creation
fails or bootstrap has an uncertain outcome, retain the suspension marker and
inspect the Azure deployment, Pulumi state, and bootstrap markers before
recovery. Never delete bootstrap markers or blindly rerun bootstrap.
