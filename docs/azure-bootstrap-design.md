# Azure-side etcd bootstrap

The deployment workflow creates an Azure Deployment Script in a dedicated
Container Instances subnet. It reaches the private Talos API without giving
the GitHub runner a tailnet or cluster connection. It bootstraps etcd only
for a fresh cluster; do not switch bootstrap modes on an existing cluster.

To limit costs, the lab uses the Azure Load Balancer for node and router
egress rather than provisioning a NAT Gateway. The bootstrap container uses
a separate subnet and does not use that load balancer. Microsoft documents
NAT Gateway as the supported outbound configuration for VNet-integrated ACI,
so the container's no-NAT setup is outside that supported configuration.
Azure Resource Manager is reached through a public service endpoint.

## Shared prerequisites

1. Choose a non-overlapping `bootstrapSubnetCIDR` within the lab VNet in the
   untracked lab JSON. The infrastructure stack creates a delegated subnet,
   NSG, and Storage service endpoint. Its NSG denies inbound and internet
   egress, while allowing Storage on TCP 443/445 and Azure Resource Manager
   on TCP 443. The node NSG allows this subnet to reach the control-plane
   Talos API on TCP 50000. Azure service tags cover more than these accounts;
   review effective rules, routing, DNS, and egress policy.
2. The stack creates a managed identity, script-file storage, marker storage,
   and a marker container. The script account permits shared-key access and
   Azure trusted-services bypass for Deployment Scripts. Marker storage uses
   Entra authorization, versioning, and 30-day soft delete. Restrict identity
   assignment, account keys, container access, and storage administration.
3. An Azure administrator applies the infrastructure stack and its protected
   role assignments: **Storage File Data Privileged Contributor** scoped to
   the script account, and **Storage Blob Data Contributor** scoped to the
   marker container. The latter includes delete access. The deployment identity
   needs Deployment Script, ACI, storage, subnet join, and identity assignment
   permissions, but need not have role-assignment write permission. Verify the
   assignment scopes and allow for propagation.

The shared resources and role assignments remain after cluster-only teardown.
Protect marker storage and maintain an independent backup; versioning and
soft delete are not substitutes for one. Azure attempts to clean up script
containers, but cleanup can fail; monitor resources and charges.

## Configure a new cluster

Retrieve `bootstrapSubnetID`, `bootstrapIdentityID`,
`bootstrapIdentityPrincipalID`, `bootstrapScriptStorageAccount`, and
`bootstrapMarkerStorageAccount` from the infrastructure stack. In the
protected Talos stack configuration, set:

```yaml
lab:enableTalosNodes: "true"
lab:bootstrapCluster: "true"
lab:bootstrapMode: azure
lab:bootstrapSubnetID: <bootstrapSubnetID>
lab:bootstrapIdentityID: <bootstrapIdentityID>
lab:bootstrapScriptStorageAccount: <bootstrapScriptStorageAccount>
lab:bootstrapMarkerStorageAccount: <bootstrapMarkerStorageAccount>
lab:bootstrapMarkerContainer: bootstrap-markers
```

`lab:enableBootstrapEgress` must be unset or false. Update the protected
`LAB_CONFIG_JSON`, `PULUMI_INFRASTRUCTURE_CONFIG`, and `PULUMI_TALOS_CONFIG`
secrets when their source files change. Run **Deploy foundation** on `main`;
after teardown, use a manual dispatch. The workflow compares the configured
bootstrap resources with the infrastructure outputs and checks the Talos
state before applying. Do not bypass these checks with direct Pulumi updates.
Review the configuration before approving: the workflow previews and applies
in the same job.

The runner stages the pinned public `talosctl` binary in the image container;
the script checks its checksum. Restrict write access to the image container.
The script receives the Talos client configuration through secure deployment
parameters and stores it in a private temporary file. Privileged Azure
administrators and container operators remain within the trust boundary.

## Bootstrap safeguards and recovery

The script waits for Talos, checks for an existing responding etcd cluster,
and atomically writes an `attempted` marker before making one bootstrap call.
It writes `succeeded` after success. A success marker makes a repeat a no-op;
an attempt without success requires operator inspection. Markers are keyed to
the cluster CA and must persist across cluster cycles.

If creation fails or the outcome is uncertain, inspect the cluster, Azure
deployment, Pulumi state, and both markers before recovery. Never delete
markers, recreate marker storage, unprotect resources, or rerun bootstrap as
a shortcut. A deployment that created VMs but did not record its bootstrap
resource is stopped by the fresh-stack guard.

The workflow does not check Kubernetes health. After deployment, verify node
readiness, Flannel, DNS, Service routing, and cross-node pod connectivity
through [cluster access](cluster-access.md).

## Removing previously enabled NAT egress

First confirm that no bootstrap script is running. Set
`lab:enableBootstrapEgress` to `false` in the same infrastructure stack
configuration and preview a targeted update for the bootstrap subnet,
`bootstrap-egress` NAT gateway, and `bootstrap-egress` public IP. Apply only
if the preview detaches and deletes those egress resources, then verify their
removal. Preserve marker storage and do not rerun bootstrap for cleanup.

See Microsoft's guidance on [private deployment scripts](https://learn.microsoft.com/en-us/azure/azure-resource-manager/bicep/deployment-script-vnet)
and [ACI outbound networking](https://learn.microsoft.com/en-us/azure/container-instances/container-instances-nat-gateway).
