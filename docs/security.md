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
  tokens belong in Git, logs, workflow artifacts, VM custom data or examples.
  A private repository and `.gitignore` do not make secrets safe.
- Until provider behavior is validated, assume generated Talos secrets,
  kubeconfig, client configuration and machine configuration can leak unless
  marked with `pulumi.ToSecret` / `additionalSecretOutputs` and verified in
  encrypted state. `pulumi stack export --show-secrets` is unsafe.
- GitHub PR validation has read-only permissions and no cloud or tailnet
  credentials. There are no privileged deployment workflows in this revision.
  Future OIDC trust must match the specific repo and protected environment,
  use minimal scoped roles and never run untrusted PR code with credentials.
- NSGs and no NIC public IP are defense in depth; the public egress LB must
  have no inbound rules. The example grants node-to-node traffic only from
  node IPs, not arbitrary VNet clients. Review effective Azure rules and
  route identity before use.
- The Tailscale proxy authenticates identity; Kubernetes RBAC determines
  authorization. Never grant every tailnet member cluster-admin. Separate
  personal admin, CI and read-only principals.
- Use conventional commits. Review dependencies, immutable action SHAs and
  current upstream security advisories before upgrades.
