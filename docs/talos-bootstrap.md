# Talos first-boot configuration

**Status: verified in the reference Azure deployment.** This optional path
provisions Talos nodes with a generated machine configuration on their first
boot. The separate bootstrap gate initializes etcd; Talos installs Flannel
and kube-proxy. The Flannel configuration enables NetworkPolicy enforcement
and binds its policy metrics to loopback. Review
the security trade-off, manual RBAC and expected VM/storage costs before
enabling `lab:enableTalosNodes`.

## What the deployment does

1. The Talos stack creates a protected Talos `MachineSecrets` resource. Its
   persistent cluster secrets and client configuration are marked as Pulumi
   secret outputs and encrypted by the stack's dedicated Key Vault key.
2. The workflow downloads the pinned Talos Azure VHD over HTTPS from the
   official Image Factory. It uploads the VHD once as a page blob to a
   dedicated image cache in the lab resource group. The account disables
   shared-key access and uses Entra ID for writes. Only the image container is
   configured for anonymous blob reads, required by Azure Compute when
   creating a managed image from the VHD.
3. The Talos provider generates separate control-plane and worker machine
   configurations from the persistent secrets. The configuration keeps
   the default Flannel CNI and kube-proxy, and sets the lab's pod/service networks.
   Pulumi marks each configuration and the base64-encoded Azure custom data as
   secret. Azure receives that data in the VM model at creation.
4. Nodes use their private subnet NICs, no public IP, disabled password
   authentication and no Azure VM agent. The public-only SSH key is included
   because Azure's Linux VM API requires a provisioning key; Talos does not
   use it to enable SSH. No private key is generated or retained by this
   project.

The existing deployment gates remain in force: the protected Talos stack
requires explicit approval and `lab:enableTalosNodes=true`. The separate
`lab:bootstrapCluster` gate defaults to false. The infrastructure
stack creates the image cache only while Talos nodes are enabled. Disabling
the flag removes the Talos VM resources and cache, but the protected PKI
resource remains in the Talos stack and prevents accidental deletion until it
is explicitly unprotected. With nodes disabled, that stack may persist PKI but
creates no billable Azure resources.

## Trust boundaries and limitations

- **Azure custom data is not secret from Azure administrators.** Marking it as
  a Pulumi secret encrypts the Pulumi state and redacts CLI output, but does
  not stop sufficiently privileged Azure control-plane principals from
  reading VM model/custom-data values. Restrict VM read, VM write, NIC/NSG
  changes, state access and Key Vault decrypt permissions. Do not put an
  unrelated credential or long-lived user key in custom data.
- Azure custom data cannot be updated for an existing VM. A changed
  configuration may require VM replacement; review every preview and never
  assume configuration changes will be applied in place. The bootstrap process
  must not regenerate cluster secrets on each deployment.
- The image cache is **publicly readable by blob URL** and contains only the
  version-pinned public Talos OS image, not cluster secrets. The deployment
  identity needs the separately administered `Storage Blob Data Contributor`
  role at the lab resource-group scope to upload it. An Azure policy that
  forbids public blob access blocks this design and must not be bypassed.
- The Azure subnet NSG allows traffic among the configured node IPs and TCP
  6443/50000 from the management router, then denies other inbound traffic.
  The source configuration removes the former maintenance-only NIC NSG. Its
  existing Azure associations remain until the infrastructure stack is
  updated; that update runs before node creation in the deployment workflow.
  Verify deployed subnet rules, NIC associations and effective rules before
  using Talos or Kubernetes APIs. Restrict Tailscale grants: router SNAT makes
  permitted tailnet clients appear as the router.
- Each node receives configuration on first boot. With the default provider
  mode, setting `lab:bootstrapCluster=true` creates a protected
  `MachineBootstrap` resource and requires the Pulumi process to have a
  trusted private route to the Talos API. The GitHub runner has no such
  route. The separate [Azure-side path](azure-bootstrap-design.md) does not
  require one; etcd bootstrap was verified separately on an isolated fresh
  cluster, but the Flannel lifecycle has not been. Never enable
  bootstrap on an existing cluster without reconciling its state. If the
  outcome or state update is uncertain, inspect the cluster and state rather
  than blindly retrying.
  The legacy Cilium platform stack is incompatible with the current Flannel
  configuration. Kubeconfig delivery and Kubernetes
  health checks remain separate. Do not treat successful machine configuration
  as a ready cluster.
- Image staging, first boot and initial bootstrap succeeded in the reference
  deployment. Upgrades, recovery and custom-data access controls still require
  verification. Unit tests use Pulumi mocks and do not validate Azure's
  control plane.

## Before enabling nodes

1. Read [manual prerequisites](prerequisites.md), [security](security.md) and
   [architecture](architecture.md); review actual Azure prices and quotas.
2. Have an Azure administrator assign Storage Blob Data Contributor to the
   deployment identity at the lab resource-group scope. Verify the separate
   Talos Key Vault key and encrypted state access.
3. Set the public-only `AZURE_TALOS_PROVISIONING_PUBLIC_KEY` repository
   environment variable. Use a canonical Ed25519 public key, not a personal
   login key. Keep it stable for the VM lifetime; Azure retains it in the VM
   model even though Talos does not enable SSH.
4. Set a supported pinned Talos version, Kubernetes version and
   `lab:enableTalosNodes=true` in the protected Talos stack config. Review the
   configuration, node count, image storage and VM costs. Approve the protected
   deployment only after checking the preview.
5. After provisioning, verify VM/NIC resource IDs, current boot and effective
   NSG rules through trusted Azure control-plane access. Confirm that secrets
   are absent from ordinary logs and that Azure custom-data access is limited
   to trusted operators. Do not use Talos APIs until the private route and
   Tailscale grants are verified.

The Talos stack exports `talosconfig` as a Pulumi secret. Retrieve it only
through a trusted operator into protected storage; never print it or include it
in CI artifacts. After nodes are configured and their identity and private
access are verified, the default provider path requires a connected operator
to set `lab:bootstrapCluster=true`, review the protected bootstrap resource and
apply it once. Preserve that flag and protected state afterwards. For a fresh
cluster, the alternative Azure path is described separately. Do not switch
an existing cluster between paths.

The image-cache endpoint is a public data endpoint for a non-sensitive
operating-system artifact. If public blob access is unacceptable in the
subscription, do not enable this path; implement a private Azure-supported
image import mechanism before deployment instead.
