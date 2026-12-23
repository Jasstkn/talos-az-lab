# Recovery and lifecycle

The cluster and router exist, but automated backups and post-deletion recovery
are not implemented. Do not treat these notes as a tested disaster-recovery
runbook. See [cluster-only teardown](cluster-teardown.md) before deleting nodes.

- Preserve the bootstrap passphrase and a separate protected state backup
  outside the Azure state resource group. Verify restoration on isolated
  infrastructure without logging plaintext secrets.
- Blob versioning and soft delete provide recovery options for accidental
  modification or deletion. Check the correct checkpoint and lock status
  before restoring. Do not blindly overwrite state or delete locks while an
  update may still be running.
- Recover a soft-deleted vault/key rather than recreating it; purge protection
  delays permanent deletion. Prior state checkpoints may use old key versions
  or passphrases; retain them and test decryption.
- Future cluster recovery must validate a recent encrypted etcd snapshot,
  stable PKI, Talos API access and independent management router. Never
  re-bootstrap etcd on an existing cluster as a generic repair step.
- Talos and Kubernetes upgrades require pinned compatible versions, backups,
  serial drain/upgrade and health checks. No upgrade automation exists yet.
