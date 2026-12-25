# Prerequisites

Review the [architecture](architecture.md), Azure prices and quotas, and
the intended security boundaries before provisioning. Budget alerts do not
cap spending.

## Operator workstation

- Go 1.27.5+, Pulumi 3.282.0, Git, and Azure CLI. Cluster access also
  requires Tailscale, `talosctl` compatible with the configured Talos version,
  and `kubectl` compatible with the cluster.
- An Azure login in the intended tenant and subscription:
  `az login` and `az account set --subscription <subscription-id>`.
- A trusted device with an approved tailnet route and grants for TCP 50000
  and 6443 to the control plane.
- An untracked lab configuration with CIDRs checked against Azure, home, VPN,
  and tailnet routes. The validator cannot discover routes omitted from the
  configuration.
- Secure, independently recoverable storage for the bootstrap passphrase,
  Pulumi state backups, and historical Key Vault keys. Treat state and cluster
  credentials as sensitive.

## Azure and GitHub administration

- An Azure subscription with suitable regional VM capacity and quota. Register
  `Microsoft.Compute`, `Microsoft.Network`, `Microsoft.Storage`,
  `Microsoft.KeyVault`, `Microsoft.ManagedIdentity`, `Microsoft.Authorization`,
  `Microsoft.Consumption`, `Microsoft.ContainerInstance`, and
  `Microsoft.Resources` as required.
- Unique names for the state storage account and Key Vault, and a budget
  recipient. Confirm the subscription billing currency before setting the
  budget amount.
- An Azure administrator to grant scoped management and data-plane permissions,
  including state container Blob Data Contributor, Key Vault Crypto User,
  and the deployment identity's image upload permissions. The administrator
  must also apply the infrastructure stack initially because it creates
  bootstrap role assignments. See [foundation setup](bootstrap.md) and
  [Azure bootstrap](azure-bootstrap-design.md).
- A protected GitHub `lab` environment, required reviewers, main-branch
  restrictions, and an exact repository/environment OIDC federation subject.
  Check that the repository's GitHub plan supports the intended protections.
- A Tailscale administrator to configure the router's federated identity,
  approve its routes, and restrict grants to authorized clients. The router
  requires an Entra audience application and service principal.

State storage and Key Vault use public Azure service endpoints by default.
Configure network restrictions compatible with operators and hosted runners.
The public image container contains the Talos VHD; an Azure policy prohibiting
public blob reads blocks that image-import approach.
