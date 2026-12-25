# Talos first boot

The Talos stack generates machine configuration from persistent, protected
cluster secrets. It configures the lab pod and service networks, Flannel,
NetworkPolicy enforcement, and kube-proxy. The Azure bootstrap path initializes
etcd separately; see [Azure-side bootstrap](azure-bootstrap-design.md).

## Provisioning

1. The workflow stages the version-pinned public Talos Azure VHD in a dedicated
   image account. Writes use Entra authorization; the image container permits
   anonymous blob reads for Azure Compute. It contains no cluster secrets.
2. The Talos provider generates separate control-plane and worker machine
   configurations. Pulumi marks the secrets, client configuration, and VM
   custom-data inputs as secret.
3. Azure creates private VMs with no public IP, password authentication, or
   Azure VM agent. Azure requires a public provisioning key; Talos does not use
   it to enable SSH.
4. An Azure Deployment Script bootstraps etcd. Talos installs Flannel and
   kube-proxy from machine configuration.

The Talos stack requires `lab:approvedToProvision=true`,
`lab:enableTalosNodes=true`, pinned compatible versions, and a stable
`AZURE_TALOS_PROVISIONING_PUBLIC_KEY`. Azure bootstrap additionally requires
`lab:bootstrapCluster=true` and the settings in
[Azure-side bootstrap](azure-bootstrap-design.md).

## Security and operations

- Azure custom data is readable by sufficiently privileged Azure control-plane
  principals. Pulumi secret annotations do not prevent that access. Restrict VM
  reads and writes, NIC/NSG changes, state access, and Key Vault decryption.
- Azure custom data cannot be updated in place. Configuration changes may
  require VM replacement; review previews and preserve the cluster PKI.
- The public image cache is readable by blob URL. Its contents are public OS
  artifacts only; restrict writes and do not bypass Azure policy that forbids
  public blob access.
- The node NSG permits configured node-to-node traffic and management API
  traffic from the router. Validate effective Azure rules and Tailscale
  grants. Router SNAT hides individual client identities from the NSG.
- Never bootstrap an existing cluster as a repair shortcut. Inspect state,
  cluster health, and bootstrap markers if an operation has an uncertain
  outcome.

The stack exports `talosconfig` as a Pulumi secret. For private access and
kubeconfig retrieval, follow [cluster access](cluster-access.md). A successful
deployment is not a substitute for checking Kubernetes and networking health.
