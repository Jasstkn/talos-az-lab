# Architecture, validation and implementation plan

Validated against linked documentation on 2026-12-21. This is a staged
foundation, not a working cluster.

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
The foundation and optional router VM have been deployed through GitHub
Actions; the router has enrolled in Tailscale. Node routing remains untested.

The node NSG allows traffic among explicitly listed node IPs and TCP 6443 and
50000 from the router IP, then denies other inbound traffic. The infrastructure
project also defines a maintenance NSG on every node NIC: it permits inbound
TCP 50000 only from the router and denies all other inbound traffic. Verify
the deployed NIC association, both NSG rule sets and restrictive Tailscale
grants before booting a node; verify effective rules after boot, before using
its API. It prevents normal cluster
operation until a separately verified transition to authenticated networking
is implemented; simply reaching a node is not sufficient to remove it.
Neither NSG protects against a principal able to modify the network or attach
a NIC with a trusted IP. Router SNAT also makes all permitted tailnet clients
appear as the router, so restrictive Tailscale grants are essential.

## Findings and blockers

1. **Official Talos provider:** Pulumi's
   [Terraform provider bridge](https://www.pulumi.com/docs/iac/concepts/providers/any-terraform-provider/)
   supports Go. With Pulumi 3.282.0, `pulumi package add terraform-provider
   siderolabs/talos 0.12.0 --language go` generated a Go SDK and it compiled.
   The [provider](https://github.com/siderolabs/terraform-provider-talos/tree/v0.12.0/docs)
   supplies machine secrets/configuration, machine, bootstrap, cluster,
   kubeconfig and health resources/data sources. Lifecycle operations, Pulumi
   secrets propagation, write-only and ephemeral behavior through the bridge
   remain **unverified**. Do not equate generation with working lifecycle
   support. Pin both the bridge and provider, and review provider provenance
   and Pulumi's current supply-chain advisories before adopting.
2. **Bootstrap has a candidate solution, not yet validated on Azure:**
   Talos 1.14.8's Azure source returns `ErrNoConfigSource` when OVF custom
   data is missing, while the general acquisition documentation describes a
   maintenance-mode fallback. The proposed flow uses Azure boot diagnostics
   to retrieve a current console fingerprint and applies configuration over
   the private Talos API with fingerprint pinning. This avoids machine secrets
   in custom data, but the maintenance API does not authenticate clients.
   Network isolation and Azure access control are essential. Actual Azure
   behavior, console output, node connectivity, and provider support remain
   untested. See the [experiment and threat model](talos-bootstrap.md).
   Talos 1.14 Azure requires at least 1.14.3. Never automatically bootstrap
   etcd on an existing cluster.
3. **Router:** Tailscale [documents](https://tailscale.com/docs/features/workload-identity-federation)
   Azure managed-identity discovery on clients >=1.106.0. Tenant audience app,
   service principal, exact identity subject, scopes, routes and grants still
   require administrator setup. The router has enrolled and been reached
   over Tailscale. Subnet routing, grants for all intended clients and
   direct UDP and DERP fallback behind LB SNAT remain unverified end-to-end.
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
3. Preview/deploy networking, then validate with disposable test nodes and
   explicitly confirm no inbound management endpoint.
4. Implement an independent temporary router using short-lived WIF; prove
   enrollment, route authorization, UDP/relay and removal.
5. Resolve secure Azure Talos initial configuration and machine identity;
   validate provider lifecycle/secrets using isolated test state. Implement
   VM/image, persistent PKI, one-time bootstrap, health and upgrade gates.
6. Install pinned Cilium and Tailscale Operator, scope RBAC/grants and test
   private access, DNS, services and unauthorized users. Remove the router.
7. Implement protected OIDC deployments, trusted previews, stack isolation,
   operational recovery workflows and applications. Add end-to-end tests;
   repeat deployments and verify state confidentiality before acceptance.

Azure CCM, Azure Disk CSI, GitOps controllers, Hubble, monitoring, HA control
plane and NAT Gateway remain explicitly deferred.
