# Recovery

Keep independent, protected backups of state, the bootstrap passphrase,
historical Key Vault keys, and cluster data. GitHub secrets are write-only and
are not a recoverable backup. See [cluster lifecycle](cluster-teardown.md)
before deleting nodes.

- Blob versioning and soft delete provide recovery options for accidental
  changes. Check the checkpoint and lock status before restoring; do not
  overwrite state or delete locks while an update might be running.
- Recover a soft-deleted vault or key rather than recreating it. Historical
  checkpoints may require old key versions or passphrases.
- For cluster recovery, use a suitable encrypted etcd snapshot, the matching
  PKI, and an independent management route. Never re-bootstrap etcd on an
  existing cluster as a generic repair step.
- If a bootstrap attempt has an uncertain outcome, inspect the Azure
  deployment, Talos state, and durable markers as described in
  [Azure-side bootstrap](azure-bootstrap-design.md). Do not clear markers to
  force a retry.
- Before upgrading Talos or Kubernetes, review pinned version compatibility,
  back up data, and plan serial drains and health checks.
