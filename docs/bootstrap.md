# Deploying the Azure foundation

This procedure deploys billable resources. Obtain explicit architecture and
cost approval first; finish [manual prerequisites](prerequisites.md). The
result is **not a cluster**. Never run commands below in untrusted automation.

1. Authenticate with Azure CLI, select the intended subscription, and ensure
   the operator has the required management and data-plane permissions. Set a
   restrictive umask and use an encrypted local filesystem for Pulumi state.
2. Create a local bootstrap stack using a strong passphrase stored in an
   approved secret manager. Do not put the passphrase in shell history or Git.
   The same passphrase must be supplied for every command that needs to decrypt
   this stack. GitHub Actions runners cannot access the local Keychain: if
   automating the bootstrap stack, store it as an environment secret named
   `PULUMI_CONFIG_PASSPHRASE` and expose it only to the protected deployment
   job. GitHub secrets are write-only and do not replace a recoverable backup.
   The environment secret and branch restrictions must be tested with the
   repository's plan and visibility before enabling a deployment workflow.

   For an existing macOS Keychain item, retrieve the passphrase in a subshell
   so it is not left in the parent shell. Replace the service and account
   names with those used for your item; never print the value.

   ```sh
   (
   set -e
   cd infra/bootstrap
   umask 077
   PULUMI_CONFIG_PASSPHRASE="$(security find-generic-password -s <service> -a <account> -w)"
   test -n "$PULUMI_CONFIG_PASSPHRASE"
   export PULUMI_CONFIG_PASSPHRASE
   pulumi login --local
   pulumi stack init dev --secrets-provider passphrase
   pulumi config set lab:location swedencentral
   pulumi config set lab:groupName <state-resource-group>
   pulumi config set lab:accountName <globally-unique-storage-name>
   pulumi config set lab:vaultName <globally-unique-vault-name>
   pulumi config set lab:tenantID <tenant-uuid>
   pulumi config set lab:subscriptionID <subscription-uuid>
   pulumi config set lab:budgetStartDate <first-day-of-current-month>
   pulumi config set lab:budgetEUR 130
   pulumi config set --secret lab:budgetEmail
   pulumi config set lab:approvedToProvision true
   pulumi preview
   )
   ```

   Supply the same passphrase securely when running subsequent Pulumi commands.
   `pulumi login` changes the selected backend for the current Pulumi user.

3. Inspect the preview, including scope, name and costs, then run `pulumi up`
   only after approval. Key Vault purge protection is irreversible during its
   retention period. The project creates a subscription-wide budget; its
   amount is interpreted in the subscription billing currency, which must be
   verified as EUR before using the example. The bootstrap provider uses the
   configured tenant and subscription, independent of the CLI default. It
   creates no role assignments.
4. An authorized administrator grants the required roles on the containers
   and keys. Enforce an appropriate storage/vault network policy compatible
   with all operators before putting cluster secrets into state.
5. Back up the bootstrap passphrase and local state securely. To migrate the
   bootstrap stack to the newly created Blob backend, use Pulumi 3.282.0 and
   the [migration procedure](https://www.pulumi.com/docs/iac/concepts/state-and-backends/#migrating-between-state-backends):

   ```sh
   export AZURE_STORAGE_ACCOUNT=<globally-unique-storage-name>
   pulumi login azblob://bootstrap
   pulumi stack migrate 'file://~' dev --secrets-provider passphrase
   pulumi stack select dev
   pulumi preview
   ```

   Check the source URL with `pulumi whoami -v` **before** switching backends;
   replace `file://~` if a different local backend was used. Keep bootstrap on
   its independently backed-up passphrase provider; do not require a key the
   same stack must recreate to decrypt its own recovery state. Store any
   migration backup securely and never commit state/config files.
6. For networking, create its stack in its separate container with its separate
   Key Vault key; replace the placeholders:

   ```sh
   cd ../infrastructure
   pulumi login azblob://infrastructure
   pulumi stack init dev --secrets-provider='azurekeyvault://<vault-name>.vault.azure.net/keys/infrastructure'
   pulumi config set lab:configFile ../../config/lab.example.json
   pulumi config set lab:approvedToProvision true
   pulumi preview
   ```

   Supply your reviewed, untracked config path instead of the example.
   After reviewing the preview and costs, `pulumi up` creates networking only.
   Verify NSGs, outbound rules and network access to backend/vault in Azure.
   CI federation, router, VMs and platform are not provided.

The Azure Blob backend uses `AZURE_STORAGE_ACCOUNT` and Azure SDK
DefaultAzureCredential. Do not set account keys or SAS tokens. `ARM_*` OIDC
variables alone are not necessarily recognized by the backend. Pulumi's
Key Vault provider also uses Azure SDK credentials; verify both in CI before
enabling deployment.
