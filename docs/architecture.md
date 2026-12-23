# Architecture, validation and implementation plan

The reference deployment was verified on 2026-12-23. It is a single-control-
plane lab, not a highly available or production-ready cluster.

## Current scope

`infra/bootstrap` creates a protected storage account, six private containers,
blob versioning/soft deletion, a monthly subscription budget and a protected
RBAC-enabled Key Vault with separate keys. The Azure provider and budget
explicitly use the same subscription and tenant. `infra/infrastructure`
creates a resource group, VNet, private subnet, NSG, static private NICs and a
Standard LB with one public egress IP and explicit TCP/UDP outbound SNAT. There
are no inbound LB rules. `infra/management` creates the independently managed
router identity and optionally creates a private Ubuntu router VM. All
projects default to refusing provisioning; the router also defaults to off.
The foundation, three Talos VMs and optional router VM have been deployed.
An operator bootstrapped etcd and installed Cilium over the private route.
All three nodes were Ready, and DNS, Services and cross-node pod traffic
were verified. The router remains required for administrative access.

The node NSG allows traffic among explicitly listed node IPs and TCP 6443 and
50000 from the router IP, then denies other inbound traffic. First-boot Talos
configuration is generated from persistent PKI in the protected Talos stack
and supplied through Azure custom data. The source configuration removes the
NIC-level maintenance NSG for this direct-configuration path. Existing Azure
associations remain until the infrastructure stack is updated; that update
runs before node creation in the deployment workflow. Verify deployed subnet
rules, effective NIC rules and restrictive Tailscale grants before creating nodes.
Neither NSG protects against a principal able to modify the network or attach
a NIC with a trusted IP. Router SNAT also makes all permitted tailnet clients
appear as the router, so restrictive Tailscale grants are essential.

## Findings and blockers

1. **Official Talos provider:** Pulumi's
   [Terraform provider bridge](https://www.pulumi.com/docs/iac/concepts/providers/any-terraform-provider/)
   supports Go. With Pulumi 3.282.0, `pulumi package add terraform-provider
   siderolabs/talos 0.13.0-beta.1 --language go` generated a Go SDK and it compiled.
   The [provider](https://github.com/siderolabs/terraform-provider-talos/tree/v0.13.0-beta.1/docs)
   supplies machine secrets/configuration, machine, bootstrap, cluster,
   kubeconfig and health resources/data sources. This version is a prerelease;
   Talos 1.15 configuration, Azure first boot and a single protected bootstrap
   have been tested. Upgrade, recovery, write-only and ephemeral behavior
   through the bridge remain **unverified**. Pin both the bridge and provider,
   and review provider provenance and Pulumi's supply-chain advisories.
2. **Talos first boot has been verified in Azure:** the
   pinned Talos provider generates separate control-plane/worker configs from
   protected persistent machine secrets; Pulumi marks both secrets and VM
   custom data as secret. Azure VM custom data is immutable after creation and
   visible to sufficiently privileged Azure control-plane readers, so this is
   a deliberate trade-off, not end-to-end secret isolation. A dedicated
   storage account stages the public upstream VHD as a page blob for Azure's
   managed-image API. Azure data-plane RBAC is a manual prerequisite. Nodes
   are still gated by `lab:enableTalosNodes` and protected deployment approval.
   A separately gated protected resource can perform one-time etcd bootstrap.
   The workflow has no private API access; an opt-in
   [Azure-side bootstrap path](azure-bootstrap-design.md) is implemented but
   has not been verified on a fresh cluster. The separate
   [Cilium platform stack](cilium.md) was applied from a private operator but
   is not wired into the workflow. See the
   [first-boot design and threat model](talos-bootstrap.md).
3. **Router:** Tailscale [documents](https://tailscale.com/docs/features/workload-identity-federation)
   Azure managed-identity discovery on clients >=1.106.0. Tenant audience app,
   service principal, exact identity subject, scopes, routes and grants still
   require administrator setup. The router and node routes were used to reach
   Talos and Kubernetes. Grants for all intended clients and direct UDP and
   DERP fallback behind LB SNAT remain unverified end-to-end.
4. **Operator:** [auth-mode API proxy](https://tailscale.com/docs/kubernetes-operator/api-server-access)
   impersonates Tailscale users or tagged node identities; RBAC and grants
   must explicitly authorize each. [Operator WIF](https://tailscale.com/docs/kubernetes-operator/manage-and-configure/workload-identity-federation)
   requires publicly accessible OIDC discovery. Do not expose the private API.
   Alternative public issuer publication versus scoped OAuth credential must
   be reviewed; neither integration is implemented.
5. **State:** [Azure Blob backend](https://www.pulumi.com/docs/iac/operations/stack-management/using-a-diy-backend/)
   uses Azure SDK DefaultAzureCredential, not the Azure Native provider's ARM
   settings. [Key Vault secrets provider](https://www.pulumi.com/docs/iac/concepts/secrets/secrets-providers/)
   requires encrypt/decrypt access. Only marked secret values are encrypted;
   state as a whole remains sensitive. CI credential chain and network access
   require real-environment testing.
6. **Networking/CNI:** [Cilium guidance](https://docs.cilium.io/en/stable/installation/k8s-install-talos-linux/)
   requires no default CNI, disabled kube-proxy, host cgroup and capability
   adjustments, KubePrism endpoint and `bpf.hostLegacyRouting=true` when
   Talos host DNS forwarding is used. Disable Hubble explicitly. Test Azure
   MTU, DNS, inter-node pod traffic and SNAT exhaustion. The requested
   topology's single control plane is not highly available.
7. **Budget:** the bootstrap project defines a subscription-wide budget.
   Verify deployment and notification settings in each environment; alerts
   do not cap spending. Actual costs and
   subscription-specific pricing remain unvalidated.

## Ordered plan

1. Review architecture, actual subscription costs, manual prerequisites and
   receive approval. Inventory CIDRs, quotas and identities.
2. After approval, preview and deploy the protected backend; manually grant
   scoped roles and verify budget notifications. Verify state recovery and
   identity-based auth; migrate bootstrap state without creating a key cycle.
3. Configure the lab resource-group `Storage Blob Data Contributor` role,
   preview/deploy networking, then verify private node rules and image storage.
4. Implement an independent temporary router using short-lived WIF; prove
   enrollment, route authorization, UDP/relay and removal.
5. After explicit approval, validate first-boot custom-data exposure,
   persistent secret handling and node boot. Verify the separately gated
   one-time etcd bootstrap, Cilium, health and upgrade gates.
6. Install pinned Cilium and Tailscale Operator, scope RBAC/grants and test
   private access, DNS, services and unauthorized users. Remove the router.
7. Implement protected OIDC deployments, trusted previews, stack isolation,
   operational recovery workflows and applications. Add end-to-end tests;
   repeat deployments and verify state confidentiality before acceptance.

Azure CCM, Azure Disk CSI, GitOps controllers, Hubble, monitoring, HA control
plane and NAT Gateway remain explicitly deferred.
