# Security model and limitations

- State is confidential: Pulumi encrypts **marked secret properties**, not the
  complete state. Non-secret values and metadata remain readable to state
  readers. Restrict both state and key access, and audit their use.
- Blob shared keys and anonymous access are disabled; TLS 1.2+, versioning,
  blob/container soft delete and protected resources are configured.
  Storage and Key Vault endpoints are still publicly reachable by default,
  subject to identity authorization; restrictive network access is manual.
  Key Vault purge protection is enabled and irreversible.
- The budget email is configured as a Pulumi secret and is also sent to Azure
  as a budget notification recipient. Alerts do not impose a spending cap.
- Bootstrap uses an independent passphrase. Back up state and passphrase
  separately and securely; record resource names and recovery permissions.
  A GitHub Actions environment secret may supply the passphrase to a trusted
  job, but is write-only and is not an independently retrievable backup.
  Don't lose historical encryption keys when rotating; old checkpoints can
  still require the old provider/key.
- No real credentials, machine configuration, kubeconfig, private keys or
  tokens belong in Git, logs, workflow artifacts or examples. Talos machine
  configuration is intentionally passed in Azure custom data for first boot.
  Pulumi marks it secret, but Azure makes VM model data available to sufficiently
  privileged control-plane readers, and custom data cannot be updated in place.
  Do not treat Pulumi encryption as protecting Azure's control plane.
- Persistent Talos machine secrets and generated client configuration are
  marked as secret outputs on the protected Talos stack; per-node machine
  configuration and base64-encoded Azure custom data are also secret inputs.
  Verify real state and access controls before provisioning. Never use
  `pulumi stack export --show-secrets`.
- The optional image cache contains only the public, version-pinned Talos OS
  VHD. Its dedicated account disables shared keys and requires Entra ID for
  writes; only that image container allows anonymous blob reads, which Azure
  Compute needs to create the managed image. Scope `Storage Blob Data
  Contributor` to the lab resource group and restrict who can modify the
  storage account or replace the published blob.
- GitHub PR validation has read-only permissions and no cloud or tailnet
  credentials. The protected deployment workflow uses an exact immutable
  repository/environment OIDC subject and scoped Azure roles. It never runs
  untrusted PR code with deployment credentials.
- The optional router uses an Azure managed identity and Tailscale federation,
  without auth keys in custom data. The VM has no public IP, password or
  enabled SSH service after cloud-init. Azure requires a provisioning public
  key; generate it without retaining its private key. Azure Run Command is a
  separate, privileged recovery path when the VM agent is working. Restrict its
  Azure RBAC permissions.
- NSGs and no NIC public IP are defense in depth; the public egress LB must
  have no inbound rules. The example grants node-to-node traffic only from
  node IPs, not arbitrary VNet clients. Review effective Azure rules and
  route identity before use.
- The Tailscale proxy authenticates identity; Kubernetes RBAC determines
  authorization. Never grant every tailnet member cluster-admin. Separate
  personal admin, CI and read-only principals.
- Use conventional commits. Review dependencies, immutable action SHAs and
  current upstream security advisories before upgrades.
