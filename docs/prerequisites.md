# Manual prerequisites and ownership

Nothing here is created automatically unless explicitly noted. Review and
approve the [architecture](architecture.md) and expected costs first; do not
deploy Azure resources or alter the tailnet before approval.

## Local

- Go 1.27.5+, Pulumi CLI 3.282.0, Git, Azure CLI and an authenticated
  Tailscale client. `kubectl`, `talosctl` and Helm will be needed later, with
  versions explicitly pinned after compatibility validation.
- `az login`, `az account set --subscription ...`; use the intended tenant.
  The Azure CLI is not required for offline tests.
- Inventory all home, Azure, VPN and tailnet routes, including exit routes and
  future reservations. Update `externalCIDRs` and all project CIDRs. The
  validator checks RFC1918 ranges, known supplied routes, and Tailscale's
  100.64.0.0/10; it cannot detect routes not supplied to it.
- Azure subscription with permission to register needed resource providers,
  create resource groups, storage, vaults, keys and networking. Check
  `Microsoft.Compute`, `Microsoft.Network`, `Microsoft.Storage`,
  `Microsoft.KeyVault`, `Microsoft.ManagedIdentity`, `Microsoft.Authorization`
  and `Microsoft.Consumption` registrations and permissions.
- Verify Sweden Central SKU availability, regional and family vCPU quotas,
  image generation/architecture, and whether B-series CPU credits suffice.
  Prices and capacity are not reservations.
- Choose globally unique storage and Key Vault names; choose notification email
  addresses, and plan costs for a separate state resource group.

## Security administrators, after approval

- An Azure administrator creates or approves scoped access. The bootstrap
  project intentionally **does not create role assignments**. Give the
  bootstrap operator sufficient management-plane access and scoped Blob Data
  Contributor on each state container; grant Key Vault Crypto User on only the
  keys required by each operator. Scope carefully and test access after role
  propagation. Distinguish management-plane access from Blob/Key Vault
  data-plane access.
- Before enabling Talos nodes, grant the GitHub deployment identity
  **Storage Blob Data Contributor** on the lab resource group. The optional
  first-boot workflow uploads the public Talos VHD as an Azure page blob using
  Entra-authenticated Azure CLI access; resource-group Contributor alone does
  not include blob data actions. Role assignment administration is manual.
  The infrastructure stack creates a separate image-cache account only while
  Talos nodes are enabled. Its account key is disabled and only the
  version-pinned OS image container is publicly readable. Confirm subscription
  policy permits this public, non-secret image before enabling the stack.
- The state account and vault currently use Azure's public service endpoints,
  authenticated with Entra; network restrictions/private endpoints are **not**
  implemented. Assess and configure the needed firewall/egress policy before
  storing sensitive state. Hosted runners need a compatible access path.
- An Entra administrator must establish a user-assigned managed identity for
  GitHub deployment and create an exact GitHub repository **and protected
  environment** subject federation; review Azure RBAC least privilege.
  Provision and protect the GitHub environment, required reviewers, branch
  protections and deployment variables separately. The foundation workflow
  and required scoped roles are described in [bootstrap](bootstrap.md); its
  GitHub OIDC access has been verified on a runner. GitHub plan and
  repository visibility determine whether
  environment secrets, branch protection and required reviewers are available;
  verify the applicable [GitHub documentation](https://docs.github.com/en/actions/how-tos/deploy/configure-and-manage-deployments/manage-environments)
  and test access and enforcement before trusting them.
- The GitHub runner is not connected to the tailnet or cluster network. Do not
  configure a CI tailnet identity for the current deployment. The proposed
  [Azure-side bootstrap](azure-bootstrap-design.md) has separate network,
  identity, manual role assignment and cost prerequisites. The storage-backed
  no-NAT variant was tested on a fresh cluster but is experimental because
  Microsoft's documented ACI outbound configuration requires NAT.
- Before using [cluster-only teardown](cluster-teardown.md), review its
  destructive scope, independent backups, required operator unprotection and
  manually granted platform state/key permissions. A fresh cluster requires
  Azure-side bootstrap prerequisites and a new platform installation.
- For the future Azure management router, register a single-tenant Entra
  audience application **and service principal**, set
  `api.requestedAccessTokenVersion` to 2, and configure Tailscale federation
  with tenant issuer, application client ID as audience and router managed
  identity's object ID as subject. Tailscale >=1.106.0 supports Azure
  automatic token discovery. A human must approve advertised routes unless
  carefully scoped auto-approval is configured.
- The optional router also needs a stable Ed25519 provisioning public key in
  the protected `AZURE_ROUTER_PROVISIONING_PUBLIC_KEY` environment variable.
  Azure requires this even though cloud-init disables SSH; generate it without
  retaining the corresponding private key or using a personal login key.
- Talos Azure VMs also require a canonical Ed25519 public provisioning key in
  the protected GitHub environment variable
  `AZURE_TALOS_PROVISIONING_PUBLIC_KEY`. Azure retains this public value in the
  VM model; Talos does not use it to enable SSH, and a private key is not
  required. Keep the public value stable for the VM lifetime.
- The operator has its own identity requirements, separate from CI/router.
  Kubernetes-service-account federation requires public OIDC discovery; do not
  expose the private API to achieve it. A tightly scoped, rotated Tailscale
  OAuth credential in Key Vault is the fallback to investigate, not an
  implemented integration. Review Key Vault-to-Kubernetes secret delivery,
  logging, exposure in Pulumi state and operator-specific permissions first.
- Confirm the subscription billing currency and budget notification recipient.
  Bootstrap creates a subscription-wide monthly budget with notifications at
  70%, 90% and 100%. Azure budget alerts are notifications, not a spending
  cap; the amount is interpreted in the subscription billing currency.

Keep tokens, administrative configuration, identity tokens, state exports and
passphrases out of Git and logs; `.gitignore` is not a security boundary.
