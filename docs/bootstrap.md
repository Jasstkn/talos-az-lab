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
   The router VM, Talos VMs and platform are not provided.

The Azure Blob backend uses `AZURE_STORAGE_ACCOUNT` and Azure SDK
DefaultAzureCredential. Do not set account keys or SAS tokens. `ARM_*` OIDC
variables alone are not necessarily recognized by the backend. Pulumi's
Key Vault provider also uses Azure SDK credentials. The GitHub workflow selects
`AzureCLICredential` explicitly so the SDK uses the OIDC-authenticated Azure
CLI session rather than the hosted runner's unrelated managed identity.

## Protected GitHub foundation deployment

### Migrating an existing environment

GitHub environments cannot be renamed in place. Before switching either
workflow to `lab`, finish any active deployment or teardown and:

1. Create `lab` with the same required reviewers and `main`-only branch
   policy as `bootstrap`. Copy the environment variables and restore the
   environment secrets from trusted backups. GitHub does not expose existing
   secret values for copying. Do not remove the old environment yet.
2. On a trusted operator machine, select the existing bootstrap stack and set
   `lab:githubEnvironment` to `lab` in its untracked configuration. Update
   the `lab` environment's `PULUMI_BOOTSTRAP_CONFIG` secret from this reviewed
   configuration. Keep the bootstrap passphrase and all other secrets out of
   logs and Git.
3. Using the operator's Azure credentials, preview the bootstrap stack change
   and confirm that it changes only the GitHub federated credential's subject
   from `environment:bootstrap` to `environment:lab`. Apply only the reviewed
   change. If the preview proposes replacement of a protected resource or
   other changes, stop and investigate.
4. Merge the workflow change and verify an approved `lab` run can authenticate
   and access its state. Until the workflows are switched, the existing
   `bootstrap` workflows cannot authenticate after the subject is changed.
   Keep the old environment for rollback until the new one is verified;
   reverting also requires restoring the old federation subject.

`.github/workflows/deploy.yaml` runs on pushes to `main` or manual dispatch,
after approval of the `lab` environment. It previews and updates the
bootstrap, infrastructure and management stacks in that order, followed by
the optional Talos stack when configured. It does not install the platform or
give the runner a private cluster route. The optional
[Azure-side bootstrap](azure-bootstrap-design.md) has not yet been verified on
a fresh cluster. GitHub OIDC and the foundation and node deployments have
been verified on a hosted runner.

An administrator must first create and protect the `lab` environment and
configure the repository's main-branch protections. Bootstrap the deployment
identity once with an exact OIDC subject
`repo:<owner>@<owner-id>/<repository>@<repository-id>:environment:lab`,
issuer
`https://token.actions.githubusercontent.com` and audience
`api://AzureADTokenExchange`. This requires GitHub's immutable subject format;
repositories using the older format must opt in before using this setup. Set
the exact owner and repository IDs in the bootstrap stack configuration. The
identity needs management-plane access to
the state and lab resource groups and the subscription budget, Blob Data
Contributor on the three project containers, and Key Vault Crypto User on
the infrastructure and management keys, plus the Talos key if its stack is
enabled. Before enabling Talos nodes, also grant the GitHub deployment identity
**Storage Blob Data Contributor** at the lab resource-group scope. This
separate data-plane role lets the workflow upload the public Talos VHD as an
Azure page blob; Contributor on the resource group alone does not grant blob
data access. The currently configured identity has Contributor on both
resource groups and Cost Management Contributor on the budget; these roles can
modify resources and incur costs. Role assignment administration remains
manual. Restrict changes to the deployment identity, branch and environment
reviewers.

Set environment variables `AZURE_STORAGE_ACCOUNT`, `AZURE_KEY_VAULT_NAME`,
`AZURE_CLIENT_ID`, `AZURE_TENANT_ID` and `AZURE_SUBSCRIPTION_ID`. Set
environment secrets `PULUMI_CONFIG_PASSPHRASE`, `PULUMI_BOOTSTRAP_CONFIG`,
`PULUMI_INFRASTRUCTURE_CONFIG`, `PULUMI_MANAGEMENT_CONFIG`,
`PULUMI_TALOS_CONFIG` and `LAB_CONFIG_JSON`. The four project configuration
secrets contain the complete
corresponding `Pulumi.dev.yaml` files, including the original secrets-provider
metadata; the lab secret contains the reviewed JSON configuration.
`PULUMI_TALOS_CONFIG` is optional and the workflow skips the Talos project
unless its secret is configured. To enable nodes, set
`lab:enableTalosNodes=true`, provide supported Talos/Kubernetes versions and
the public-only `AZURE_TALOS_PROVISIONING_PUBLIC_KEY` variable. The public key
satisfies Azure VM provisioning requirements; Talos does not use it to enable
SSH, and no private key is needed. The workflow stages only the public pinned
VHD and sets its URL automatically. A separate approval and reviewed
deployment are required before node creation. Read the
[first-boot design and limitations](talos-bootstrap.md) before enabling it.
Update
these secrets whenever their source configurations change. Keep independent,
recoverable backups; GitHub secrets cannot be read back. Never commit them.

Initialize the management stack in its own container using its own Key Vault
key before supplying its config. Each stack must be explicitly approved to
provision. The workflow fails before running Pulumi if scope, providers or
configuration fail its preflight checks.

## Optional temporary router

The router defaults to disabled. To enable it, first configure a Tailscale
federated identity scoped to the router's managed identity and the
`tag:talos-lab-router` tag, then set the non-secret environment variables
`TAILSCALE_ROUTER_CLIENT_ID` (Tailscale's credential client ID) and
`TAILSCALE_ROUTER_AUDIENCE` (the Entra audience application's client ID).
Azure requires an SSH public key even though this router disables SSH. Supply
an Ed25519 public key as `AZURE_ROUTER_PROVISIONING_PUBLIC_KEY`; generate it
without retaining its private key. Keep the public value stable for the VM's
lifetime. Do not use a personal login key.

For initial setup, from the repository root, after replacing `<owner/repo>`:

```sh
key="$(go run ./cmd/router-provisioning-key)" &&
  test -n "$key" &&
  printf '%s' "$key" | gh variable set AZURE_ROUTER_PROVISIONING_PUBLIC_KEY \
    --env bootstrap --repo <owner/repo>
unset key
```

Do not rerun this for an existing router: changing the key can cause VM
replacement. The command keeps only the public key and discards the private
key in memory.

Set `lab:enableManagementRouter` to `true` in the protected management stack
config secret only after reviewing VM and disk costs. The workflow obtains the
subnet and outbound backend pool IDs from the infrastructure stack.

The VM has no public IP or password; cloud-init disables its SSH server. It
uses pinned Ubuntu and Tailscale versions and advertises only node /32 routes, with
subnet-route SNAT. Its Tailscale enrollment, effective NSG rules, direct UDP,
DERP fallback and route access must be tested before using it. A tailnet
administrator must approve the advertised routes and restrict grants to
authorized clients; creating the credential alone does not grant access.
The router defaults to `Standard_B1ms`; override `lab:routerVMSize` only after
checking regional availability, quota, compatibility and current costs.
Azure Run Command requires a working VM agent and privileged Azure access and
is a recovery path, not a replacement for tested Tailscale connectivity.
When enabled, the workflow uses Run Command to require successful cloud-init
and Tailscale enrollment. It fails if the VM agent or enrollment is not ready;
device approval may be needed. Route approval and traffic tests are separate.

Setting the flag to `false` removes the router VM, its OS disk and NIC; it
keeps the protected managed identity. This is billable until removal and
does not deploy Talos. The infrastructure source now attaches node NICs only
to the subnet NSG; existing NIC-level maintenance NSG associations are removed
when the infrastructure stack is next applied. That update runs before node
creation in the workflow. Talos nodes receive their configuration on first
boot. The VHD cache is created only when the Talos node flag is enabled; its
image blob is publicly readable because Azure Compute needs an accessible
source VHD. The blob contains no cluster secrets. Verify effective NSG rules
and Azure role scope before enabling the Talos stack.
