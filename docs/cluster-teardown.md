# Cluster-only teardown and recreation

The manually dispatched **Cluster-only teardown** workflow supports the
current `dev` stack with its pinned provider bootstrap. It deletes the node VMs,
their OS disks, the Talos managed image and bootstrap record, the Cilium
platform stack's current state, and the Talos machine secrets. **Etcd and all
data on the node disks are lost.** Verify independent backups first.

The router and its identity, resource group, network, NSGs, load balancer,
public IP, node NICs, image cache, state account and keys remain and may incur
charges. The workflow never operates on the management or infrastructure
stacks. It refuses unexpected platform resources, additional node data disks,
or unexpected NIC and disk deletion settings.

The current platform state and PKI are removed; encrypted historical state
versions and backups can still contain the old credentials. Protect them
according to the retention policy. The next cluster creates new PKI and
requires Cilium to be installed again. Retained Azure bootstrap markers are
keyed to the old CA and must not be deleted or reused as a repair shortcut.

## Manual prerequisites

- Review data loss, backups and cost; verify the protected `bootstrap`
  environment's reviewers. Stop and coordinate all local Pulumi, Azure and
  other automation for these stacks. GitHub serializes this workflow with
  normal deployment, but cannot lock out local operators or unrelated Azure
  clients.
- The GitHub deployment identity needs its existing Talos permissions, lab
  VM/image read and delete permissions, **Storage Blob Data Contributor** on
  the `platform` state container, and **Key Vault Crypto User** on the
  `platform` key. An Azure administrator must grant and verify these roles.
  No direct platform blob-data assignment was found for the deployment
  identity during inspection; verify its effective access. The workflow reads
  decrypted cluster identity and kubeconfig
  only in memory to confirm the platform stack belongs to this cluster; it
  does not print them, upload artifacts, or connect to the private cluster.
- A trusted operator needs Azure CLI and Pulumi configured for the same
  `AZURE_STORAGE_ACCOUNT`, `dev` stack and state backends. Never print or
  commit state exports, stack secrets or credentials.

## Delete the cluster

1. On `main`, manually run **Cluster-only teardown**, phase `prepare`, with
   confirmation `DELETE CLUSTER`; approve the protected environment. The
   workflow validates the live node NIC/disk settings and compares the
   platform kubeconfig's endpoint and CA to the Talos state. It then writes a
   persistent deployment-suspension marker. It does not delete compute.
2. Verify preparation succeeded and check that the marker prints `true`:

   ```sh
   az storage blob exists --auth-mode login \
     --account-name "$AZURE_STORAGE_ACCOUNT" --container-name talos \
     --name lifecycle/dev/cluster-teardown-suspended --query exists -o tsv
   ```

   On the trusted operator's machine, explicitly unprotect only the two
   records below. Select the corresponding existing stack in each directory:

   ```sh
   # From infra/talos
   pulumi login azblob://talos
   pulumi stack select dev
   pulumi state unprotect --stack dev \
     'urn:pulumi:dev::talos-az-lab-talos::talos:index/machineBootstrap:MachineBootstrap::etcd-bootstrap'

   # From infra/platform
   pulumi login azblob://platform
   pulumi stack select dev
   pulumi state unprotect --stack dev \
     'urn:pulumi:dev::talos-az-lab-platform::kubernetes:helm.sh/v3:Release::cilium'
   ```

   Do not unprotect the Talos machine secrets yet, use `--all`, or use
   `--ignore-protect`. The workflow never unprotects resources.
3. Run phase `delete` with confirmation `DELETE CLUSTER` and approve it. It
   checks the suspension, validates a targeted Pulumi preview and applies its
   saved plan. After verifying the node VMs and their OS disks are gone, it
   removes the matching Cilium release and provider **from state only**, then
   removes the empty platform stack. It does not attempt to contact Kubernetes.
   The provider bootstrap delete is a no-op against the cluster.
4. After the `delete` run succeeds, in `infra/talos` select the `azblob://talos`
   `dev` stack and explicitly unprotect the old PKI:

   ```sh
   pulumi login azblob://talos
   pulumi stack select dev
   pulumi state unprotect --stack dev \
     'urn:pulumi:dev::talos-az-lab-talos::talos:index/machineSecrets:MachineSecrets::cluster-secrets'
   ```

   Run phase `purge-pki` with confirmation `DELETE CLUSTER` and approve it.
   It refuses to proceed until node VMs, node disks and platform state are
   gone, and then removes the old machine secrets and Talos stack outputs
   using a targeted, validated plan. Verify the run succeeds.

The suspension marker remains throughout and after deletion. Normal GitHub
deployment with Talos configured fails closed while it exists or cannot be
checked. A direct `pulumi up` or Azure operation does not consult the marker;
operators must not bypass it.

## Prepare a fresh cluster

Re-creation is not a restore of the old cluster. Before resuming, provision
and verify the [Azure-side bootstrap prerequisites](azure-bootstrap-design.md)
and manual identity roles using a trusted operator. Update the protected
Talos configuration to enable nodes and bootstrap with
`lab:bootstrapMode: azure`, using the actual bootstrap resource IDs. The
current provider-bootstrap configuration cannot bootstrap a new private
cluster from the GitHub runner. Keep Azure bootstrap attempt/success markers
intact.

Then run phase `resume` with confirmation `RECREATE CLUSTER` and approve it.
It refuses to resume unless the old PKI, node VMs, node OS disks and platform
stack are absent and the Azure-side bootstrap is configured. It removes only
the lifecycle suspension marker. A subsequent normal deployment can create
new Talos PKI and new nodes; reinstall [Cilium](cilium.md) from a trusted
operator after bootstrap. A queued or later normal deployment may start as
soon as suspension is removed.

Azure-side bootstrap without NAT remains experimental, as described in its
design document. The complete teardown/recreation sequence has **not** been
tested against a disposable Azure cluster. Do not rely on it as a disaster
recovery runbook.

If any phase fails or is interrupted, keep the suspension marker. Verify no
deployment is active and inspect the checkpoints and Azure resources with a
trusted operator before retrying. Do not clear locks, unprotect other resources
or re-bootstrap etcd as a generic repair. An Azure or state administrator can
change the marker; restrict and audit those privileges.
