# Azure-side etcd bootstrap

**Status: verified on an isolated fresh Azure cluster.** The script bootstrapped
etcd; a separate private script verified membership and both markers, and a
repeat execution succeeded. Targeted removal of the temporary NAT gateway and
public IP was also verified. The current reference cluster is already
bootstrapped and continues to use its protected Talos provider resource. Do
not switch that cluster to Azure bootstrap or run bootstrap again.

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
   inbound NSG and a storage service endpoint. During deployment the
   orchestrator temporarily adds a NAT gateway and public egress IP.
   The node NSG permits this subnet to reach only the control-plane Talos
   endpoint on TCP 50000. The script subnet's outbound access is not otherwise
   restricted; review effective rules, routing, DNS and egress policy.
2. The stack also creates a user-assigned identity, a script-file storage
   account, and a separate protected marker account and container. Both
   accounts deny public blob access and restrict networking to the subnet.
   The file account permits shared-key access and Azure trusted-service bypass,
   which Microsoft's Deployment Script storage setup requires. The marker
   account disables shared-key access and uses Entra authorization. Protect
   account keys, identity assignment, marker writes/deletes and storage
   administration; the marker account uses versioning and 30-day soft delete,
   which are not a substitute for an independent tested backup.
3. This adds billable resources. The orchestrator removes the NAT gateway and
   public IP after bootstrap succeeds or a failure before the Talos update.
   Cleanup can fail, or be skipped if a Talos update fails or may still be
   running. A forcibly terminated runner cannot perform cleanup. Azure also
   attempts to clean up the script's ACI, but cleanup can fail. Monitor all of
   these resources and charges. Review current
   regional prices and quotas, budget impact, storage and egress charges before
   enabling. Protected resources prevent accidental deletion but do not cap
   spending.
4. An Azure administrator must grant the script identity **Storage File Data
   Privileged Contributor** on the script-file account and **Storage Blob Data
   Contributor** on the marker container. The latter includes delete access:
   assess a tested narrower custom role or immutability policy and recovery
   controls before use. The deploying principal needs permissions for
   deployment scripts, ACI, storage, subnet join and identity assignment.
   The project does not create role assignments. Wait for role propagation.

For a **new cluster**, deploy the infrastructure stack first with the subnet
configured and Talos bootstrap disabled. Review the preview before applying. Retrieve its
`bootstrapSubnetID`, `bootstrapIdentityID`, `bootstrapIdentityPrincipalID`,
`bootstrapScriptStorageAccount` and `bootstrapMarkerStorageAccount` outputs;
use the principal ID and account/container resource IDs to scope the manual
role assignments. Keep the subnet, accounts and marker container intact for
the cluster lifetime. For the script account, allow the Azure trusted-services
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

The path currently pins Talos and `talosctl` to `v1.15.0`; its client binary
is downloaded from the official release and checked against the pinned
checksum. Review the protected workflow preview before approving deployment.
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

## Temporary egress recovery

If the Talos update failed, was interrupted, or the orchestrator reports
cleanup failure, check the Azure Deployment Script and deployment operations
and establish that no bootstrap execution is running before removing egress.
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
Cilium installation, kubeconfig delivery and cluster health checks remain
separate.

See Microsoft's guidance on
[private deployment scripts](https://learn.microsoft.com/en-us/azure/azure-resource-manager/bicep/deployment-script-vnet)
and [Container Instances outbound networking](https://learn.microsoft.com/en-us/azure/container-instances/container-instances-nat-gateway).
