# Candidate: private Talos bootstrap without secret custom data

**Status: source-supported design, not verified in Azure.** Do not create the
test VM until architecture and costs have been approved. This does not bypass
the current provisioning gate or implement a cluster.

## Evidence

- In Talos v1.14.8, the
  [Azure platform implementation](https://github.com/siderolabs/talos/blob/v1.14.8/internal/app/machined/pkg/runtime/v1alpha1/platform/azure/azure.go)
  obtains configuration from the OVF CD and returns `ErrNoConfigSource`
  when custom data is absent. Its network configuration independently uses
  Azure IMDS and DHCP on `eth0`.
- The [configuration acquisition flow](https://docs.siderolabs.com/talos/v1.14/configure-your-talos-cluster/system-configuration/acquire)
  describes maintenance mode when configuration remains incomplete. The
  [Azure platform description](https://docs.siderolabs.com/talos/v1.14/learn-more/talos-platform-configuration#microsoft-azure)
  also says to supply custom data, so boot and reachability in Azure must be
  tested rather than assumed.
- The [maintenance-mode documentation](https://docs.siderolabs.com/talos/v1.14/configure-your-talos-cluster/system-configuration/insecure)
  says the self-signed certificate fingerprint is printed on the machine
  console and can be verified using `--cert-fingerprint`. Talos Azure source
  sets `console=ttyS0,115200n8`. Azure
  [boot diagnostics](https://learn.microsoft.com/en-us/azure/virtual-machines/boot-diagnostics)
  collects serial output. It is not yet demonstrated that the fingerprint
  appears in the Azure boot log for this image/version.
- The [Talos provider 0.12.0 machine configuration apply schema](https://github.com/siderolabs/terraform-provider-talos/blob/v0.12.0/docs/resources/machine_configuration_apply.md)
  does not document a fingerprint input. Do not silently downgrade to an
  unpinned provider connection. Initial application may require an explicit,
  separately audited `talosctl` bootstrap step; use the provider for ongoing
  mTLS management only after verifying its behavior and secret propagation.

## Trust and access boundaries

Fingerprint pinning authenticates the **node to the bootstrap client**; the
maintenance API itself does **not authenticate clients**. Anyone who can
reach it can attempt configuration. During initial boot use a separate,
strict bootstrap NSG/NIC policy that admits TCP 50000 only from the temporary
management router, not from peer nodes, the Internet or other VNet resources.
Restrict Azure permissions to modify NICs, NSGs, routes, VM identity and
diagnostic output. The infrastructure project defines a separate maintenance
NSG on each node NIC in addition to the subnet NSG. Before creating a test VM,
verify both deployed NSG rule sets, the NIC association and restrictive
Tailscale grants. After boot, verify effective rules before using the API.
The NIC NSG intentionally blocks normal cluster traffic; an authenticated,
per-node transition to normal networking has not yet been implemented.

Use the fresh fingerprint from that specific VM's trusted Azure console or
boot-diagnostics output. Verify the VM resource ID, its NIC/private IP and the
current boot; do not copy it from a network connection to the target or rely
on stale logs. Fail closed if fingerprint evidence is missing, ambiguous or
changes; certificates can change on reboot. Secure the administrative machine
and route Tailscale access to the router using least-privilege grants. Confirm
whether subnet-router SNAT is enabled and verify effective NSG rules.

## Disposable validation, after approval

1. Create a single disposable private VM using the pinned Talos Azure image,
   with **no** secret-containing custom data, no public IP, managed boot
   diagnostics and a tightly isolated maintenance NSG. Record the image
   version, VM ID, private NIC IP and current boot time. Avoid modifying an
   existing cluster. The temporary router must be independently deployable.
2. From Azure's trusted VM boot diagnostics, obtain the fingerprint emitted
   for that boot and confirm maintenance mode. Confirm that TCP 50000 is
   reachable only through the authorized private path. If logs are missing,
   the machine fails to boot, or the expected isolation cannot be verified,
   stop; do not fall back to unauthenticated, unpinned configuration.
3. Generate an ephemeral **test-only** Talos configuration in a protected
   temporary location. From the authorized private path, first confirm a
   deliberately incorrect fingerprint is rejected without applying config.
   Then use the console fingerprint:

   ```sh
   talosctl apply-config --insecure --cert-fingerprint '<console-fingerprint>' \
     --nodes '<private-node-ip>' --file '<protected-test-config>'
   ```

   Never paste machine configuration into logs or command arguments. Do not
   reuse a real cluster's CA or machine secrets in this experiment.
4. Confirm the node leaves maintenance mode and responds using the expected
   mTLS credentials, not `--insecure`. Test whether a reboot before
   configuration changes the fingerprint and whether stale console output is
   distinguishable. Verify that custom data/state/diagnostic logs do not
   contain the test secret. Do not output its value during inspection.
5. Record evidence without secrets; destroy the disposable VM and disk and
   remove temporary credentials/configuration securely. Account for residual
   image, diagnostics and network charges. If the experiment succeeds, design
   a protected, auditable one-time application step and move each node to its
   normal network policy only after mTLS verification. Cluster PKI must
   persist across deployments, and etcd bootstrap must remain explicit and
   one-time.

Image availability, Azure managed boot diagnostics, console capture, no-config
fallback, the precise provider boundary and the authenticated second step
remain acceptance gates, not guarantees. The repository now contains a
disabled-by-default `infra/talos` stack for pinned Talos `v1.14.9` maintenance
mode. It creates no image or VM unless `lab:enableTalosNodes` is explicitly true
and separate Azure/Talos approval is recorded.
