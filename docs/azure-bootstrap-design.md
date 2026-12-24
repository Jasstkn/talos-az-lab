# Azure-side etcd bootstrap

**Status: experimental, not ready for deployment.** The combined cluster
lifecycle has not been verified.

The etcd storage-backed path was verified on an isolated fresh Azure
cluster without NAT. A separate private script verified etcd membership and
both markers; a forced repeat of the bootstrap script succeeded as a no-op.
A separate connectivity test verified that GitHub was blocked
while storage and Azure management access worked. The public Talos VHD was
copied from the reference image account after its upstream download timed out.
This does not establish Microsoft support for no-NAT ACI egress. The current
reference cluster used the protected Talos provider bootstrap. Do not switch
an existing cluster to Azure bootstrap or run bootstrap again.

The opt-in path creates an Azure Deployment Script in a dedicated
Container Instances subnet. GitHub submits the Azure deployment but does not
join the tailnet or directly connect to the Talos or Kubernetes API. Azure
control-plane permissions are still privileged: anyone able to alter the
script, deploy an arbitrary container in the subnet, or access its credentials
can potentially reach Talos. Restrict those permissions.

## Prerequisites and costs

1. Select a non-overlapping subnet inside the lab VNet, for example
   `"bootstrapSubnetCIDR": "10.10.2.0/24"` in the **untracked** lab JSON.
   The infrastructure stack creates an ACI-delegated subnet with a deny
   inbound NSG, an outbound internet-deny rule and a storage service endpoint.
   The NSG permits Azure Storage on TCP 443 and 445 and Azure Resource Manager
   on TCP 443. Azure CLI's Deployment Script wrapper needs management access
   for managed-identity login; this is a public Azure service endpoint, not
   completely private connectivity. Bootstrap does not enable a NAT gateway
   or public egress IP.
   The node NSG permits this subnet to reach only the control-plane Talos
   endpoint on TCP 50000. The broad Storage and AzureResourceManager service
   tags are not restricted to these accounts; review effective rules, routing,
   DNS and egress policy. Microsoft documents NAT Gateway as the supported
   outbound configuration for VNet-integrated ACI; this no-NAT path is
   experimental and must not be relied on as a supported deployment.
2. The stack also creates a user-assigned identity, a script-file storage
   account, and a separate protected marker account and container. Both
   accounts deny public blob access and restrict networking to the subnet.
   The file account permits shared-key access and Azure trusted-service bypass,
   which Microsoft's Deployment Script storage setup requires. The marker
   account disables shared-key access and uses Entra authorization. Protect
   account keys, identity assignment, marker writes/deletes and storage
   administration; the marker account uses versioning and 30-day soft delete,
   which are not a substitute for an independent tested backup.
3. This adds billable resources. Azure attempts to clean up the script's ACI,
   but cleanup can fail. Monitor resources and charges. Review current
   regional prices and quotas, budget impact, storage and egress charges before
   enabling. Protected resources prevent accidental deletion but do not cap
   spending.
4. The infrastructure stack creates protected role assignments granting the
   script identity **Storage File Data Privileged Contributor** on the
   script-file account and **Storage Blob Data Contributor** on the marker
   container. An Azure administrator must perform the initial infrastructure
   update because it creates role assignments. The GitHub deployment identity
   is not granted role-assignment write access. The latter role includes delete access:
   assess a tested narrower custom role or immutability policy and recovery
   controls before use. The deploying principal needs permissions for
   deployment scripts, ACI, storage, subnet join and identity assignment.
   Wait for role propagation before running bootstrap.

As a **one-time setup for a new cluster**, deploy the infrastructure stack first with the subnet
configured and Talos bootstrap disabled. Review the preview before applying. Retrieve its
`bootstrapSubnetID`, `bootstrapIdentityID`, `bootstrapIdentityPrincipalID`,
`bootstrapScriptStorageAccount` and `bootstrapMarkerStorageAccount` outputs.
Verify that both role assignments target the generated identity and only the
intended account/container. Cluster-only teardown targets the Talos and
legacy platform stacks, not these shared resources or assignments. Keep them
intact across cluster cycles. For the script account, allow the Azure trusted-services
bypass only after reviewing the resulting trust boundary.

## Enable for a new cluster

After completing the prerequisites, set these values in the protected Talos
stack configuration, using the infrastructure outputs:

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

The path currently pins Talos and `talosctl` to `v1.15.0`. The runner downloads
the public client from the official release, verifies its pinned checksum and
uploads it to the existing public Talos image container. The script downloads
it through the storage service endpoint and verifies the checksum again.
The binary is public, not a credential; protect write access because corruption
can block bootstrap. `lab:enableBootstrapEgress` must be unset or false. Update the protected
`lab` environment's `LAB_CONFIG_JSON` and `PULUMI_TALOS_CONFIG` secrets with
the subnet and resulting Azure bootstrap settings; do not commit them. After
setup, run **Deploy foundation** manually while suspended; its recreation
path does not provision or update these shared prerequisites.
Review the protected workflow preview before approving deployment.
The deployment orchestrator checks the Talos stack **before any updates** and
refuses Azure mode if it finds an existing provider bootstrap resource or
existing VMs without the Azure bootstrap deployment. The orchestrator also
checks the configured infrastructure IDs against the actual stack outputs.
Do not bypass it with a direct Pulumi invocation for this path.

The script waits for the private Talos API, refuses a responding existing etcd
cluster, and atomically creates a durable `attempted` blob before making
exactly one bootstrap call. After a successful response it creates a
`succeeded` blob. A subsequent run with a completion marker is a no-op; an
attempt marker without a completion marker is an error requiring operator
inspection, even if the original call succeeded. Checking membership is an
additional safeguard, not proof that an unhealthy cluster is fresh.

If a deployment fails after creating VMs but before recording the protected
Azure deployment resource, the fresh-stack guard stops subsequent runs.
Inspect the Talos cluster and both markers using a trusted operator before
recovery; never delete markers, unprotect resources, recreate marker storage
or blindly rerun as a shortcut. Losing or modifying marker storage invalidates
the one-time guarantee. Marker retention, exclusive use of this procedure,
state recovery and restoration of any missing deployment record must be
verified before operating this in production.

## Recovery from previously enabled egress

If an earlier deployment left temporary NAT egress behind, check the Azure
Deployment Script and deployment operations and establish that no bootstrap
execution is running before removing it.
Do not delete or alter the marker storage, and do not rerun bootstrap to clean
up networking. Once the script is terminal, use the same infrastructure
stack configuration and backend as the deployment, set
`lab:enableBootstrapEgress` to `false`, and preview a targeted Pulumi update
for the bootstrap subnet, `bootstrap-egress` NAT gateway and
`bootstrap-egress` public IP. Verify the preview only detaches and deletes
those egress resources before applying it. Confirm in Azure that both the NAT
gateway and its public IP are gone. Investigate any stack lock or uncertain
deployment state rather than forcing an update. These resources incur charges
until removed.

The script receives the Talos client configuration through an ARM
`secureString` and Deployment Script `secureValue`; the Pulumi inputs and
deployment outputs are marked secret. It writes the config only to a private
temporary file in the container and cleans it up on normal exit. Review
Azure administrator, container-exec, script-log, state and storage access:
secret annotations do not protect against privileged administrators.
Talos installs Flannel and kube-proxy from the machine configuration.
The script does not check Kubernetes or Flannel health. The combined
create/teardown cycle has not yet been verified end to end; see
[cluster teardown](cluster-teardown.md).

See Microsoft's guidance on
[private deployment scripts](https://learn.microsoft.com/en-us/azure/azure-resource-manager/bicep/deployment-script-vnet)
and [Container Instances outbound networking](https://learn.microsoft.com/en-us/azure/container-instances/container-instances-nat-gateway).
