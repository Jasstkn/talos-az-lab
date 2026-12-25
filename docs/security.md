# Security

- **State and credentials:** Pulumi encrypts marked secret properties, not the
  whole state. Restrict state and Key Vault access. Keep credentials, cluster
  configuration, state exports, private keys, and tokens out of Git, logs,
  and artifacts. Avoid `pulumi stack export --show-secrets`.
- **Recovery:** Back up the bootstrap passphrase, state, and historical key
  versions independently. Blob versioning and soft delete are recovery aids;
  Key Vault purge protection is irreversible. GitHub secrets cannot be read
  back.
- **Azure custom data:** Pulumi marks Talos machine configuration secret, but
  sufficiently privileged Azure principals can read VM model/custom data.
  Custom data is immutable for an existing VM. Restrict control-plane access
  and review VM replacements.
- **Storage:** The state account disables shared keys and public blob access.
  The bootstrap script account permits shared keys and Azure trusted-services
  bypass; marker storage uses Entra authorization. The Talos image container
  allows anonymous reads of public OS artifacts. Restrict storage writes,
  access to account keys, and identity assignment.
- **Network:** Nodes and the router have no public IPs, and the outbound load
  balancer has no inbound rules. The router uses SNAT, so enforce restrictive
  Tailscale grants in addition to NSG rules. Azure Storage and Key Vault use
  public endpoints by default; configure appropriate network access controls.
- **Automation:** GitHub PR validation has read-only permissions. Deployment
  uses a protected environment, an exact repository/environment OIDC subject,
  and scoped Azure roles. Protect the main branch and environment reviewers.
- **Bootstrap:** Restrict who can modify Deployment Scripts, assign the
  bootstrap identity, deploy containers in its subnet, or access marker
  storage. Preserve the markers and inspect uncertain outcomes instead of
  rerunning bootstrap. See [Azure-side bootstrap](azure-bootstrap-design.md).
- **Router:** The router uses managed-identity federation rather than an auth
  key, and disables password and SSH access after cloud-init. Azure Run Command
  is a privileged recovery path; restrict its permissions.
- **Costs:** Budget notifications do not cap spending. Review resource usage,
  storage, retained resources, and alerts.

Use conventional commits and review dependencies and pinned action SHAs
before upgrades.
