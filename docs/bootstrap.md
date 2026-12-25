# Foundation setup

This is the one-time setup for a new environment. It creates billable Azure
resources; review [prerequisites](prerequisites.md), network ranges, permissions,
and costs first. The protected GitHub workflow operates on initialized `dev`
stacks. Keep stack configurations, state, and credentials out of Git.

## 1. Create the state backend

Authenticate to Azure and select the intended subscription. On encrypted
storage, create the bootstrap stack with a strong passphrase supplied through
`PULUMI_CONFIG_PASSPHRASE` from a secret manager. Do not enter the passphrase
in shell history. Keep an independent backup of the passphrase and state.

```sh
cd infra/bootstrap
umask 077
pulumi login --local
pulumi stack init dev --secrets-provider passphrase
pulumi config set lab:location <azure-region>
pulumi config set lab:groupName <state-resource-group>
pulumi config set lab:accountName <unique-storage-account>
pulumi config set lab:vaultName <unique-vault-name>
pulumi config set lab:tenantID <tenant-id>
pulumi config set lab:subscriptionID <subscription-id>
pulumi config set lab:budgetStartDate <first-day-of-month-YYYY-MM-DD>
pulumi config set lab:budgetEUR <budget-amount>
pulumi config set --secret lab:budgetEmail
pulumi config set lab:approvedToProvision true
pulumi preview
```

The budget uses the subscription billing currency; confirm it is EUR before
using an amount intended as EUR. Azure Key Vault purge protection cannot be
disabled once enabled. After reviewing the preview and costs, run `pulumi up`.
An Azure administrator must grant the required state-container and Key Vault
data-plane access; management-plane access alone is insufficient.

Back up the bootstrap passphrase and local state, then migrate the stack to
its Blob container. Confirm the local source URL with `pulumi whoami -v`
before switching; replace `file://~` if the source differs.

```sh
export AZURE_STORAGE_ACCOUNT="<state-storage-account>"
pulumi login azblob://bootstrap
pulumi stack migrate 'file://~' dev --secrets-provider passphrase
pulumi stack select dev
pulumi preview
```

Keep bootstrap on the independent passphrase provider: its recovery must not
depend on a Key Vault key that the same stack creates. Pulumi backend selection
changes for the local Pulumi user when running `pulumi login`.

## 2. Configure GitHub federation

Protect the GitHub `lab` environment with reviewers and a `main` branch
restriction. In the bootstrap stack, set all five federation configuration
values and apply the reviewed preview:

```sh
pulumi config set lab:githubIdentityName <identity-name>
pulumi config set lab:githubRepository <owner/repository>
pulumi config set lab:githubOwnerID <numeric-owner-id>
pulumi config set lab:githubRepositoryID <numeric-repository-id>
pulumi config set lab:githubEnvironment lab
pulumi preview
pulumi up
```

The stack creates the managed identity and an exact immutable subject:
`repo:<owner>@<owner-id>/<repository>@<repository-id>:environment:lab`,
with issuer `https://token.actions.githubusercontent.com` and audience
`api://AzureADTokenExchange`. Configure GitHub's immutable OIDC subject format
for the repository. Restrict changes to the identity and environment.

An Azure administrator grants the deployment identity the required management
permissions on the state and lab resource groups and subscription budget,
Blob Data Contributor on the project state containers, and Key Vault Crypto
User on their keys. Before enabling nodes, grant **Storage Blob Data
Contributor** on the lab resource group for the public VHD upload. Teardown
also requires access to the `platform` state container and key. Scope access
to the required resources and allow time for role propagation.

## 3. Initialize the shared stacks

Return to the repository root, then copy and edit `config/lab.example.json` as
`.local/lab.dev.json`. Choose non-overlapping ranges and set
`bootstrapSubnetCIDR` for the dedicated bootstrap subnet. Run:

```sh
go run ./cmd/lab validate -config .local/lab.dev.json
```

Initialize `dev` in each project's matching Blob container. Use the
corresponding Key Vault key as secrets provider. For example:

```sh
cd infra/infrastructure
pulumi login azblob://infrastructure
pulumi stack init dev --secrets-provider='azurekeyvault://<vault-name>.vault.azure.net/keys/infrastructure'
pulumi config set azure-native:subscriptionId <subscription-id>
pulumi config set azure-native:tenantId <tenant-id>
pulumi config set lab:configFile ../../.local/lab.dev.json
pulumi config set lab:enableTalosImageStorage true
pulumi config set lab:approvedToProvision true
pulumi preview
```

An Azure administrator reviews the preview and runs `pulumi up` for this
initial infrastructure update, including the protected bootstrap role
assignments. Verify its outputs and allow role propagation before creating a
cluster. See
[Azure-side bootstrap](azure-bootstrap-design.md) for the required output
values and security boundaries.

Initialize `infra/management` and `infra/talos` similarly, using the
`management` and `talos` containers and their matching Key Vault keys. Use
their `Pulumi.dev.example.yaml` files as configuration references, retaining
the secrets-provider metadata generated by `pulumi stack init`. Set Azure
subscription and tenant IDs, `lab:approvedToProvision`, and the project-specific
settings. For Talos, use `lab:configFile: ../../.local/lab.dev.json` and the
Azure bootstrap settings in [Azure-side bootstrap](azure-bootstrap-design.md).
The workflow supplies the node NIC IDs and image URL.

## 4. Configure the router

Configure Tailscale workload identity federation with the router managed
identity's object ID, the tenant issuer, and an Entra audience application
and service principal. Set `lab:enableManagementRouter` in the protected
management stack configuration after reviewing its VM and disk costs.

Set `TAILSCALE_ROUTER_CLIENT_ID`, `TAILSCALE_ROUTER_AUDIENCE`, and a stable
`AZURE_ROUTER_PROVISIONING_PUBLIC_KEY` as GitHub `lab` environment variables.
Also set `AZURE_TALOS_PROVISIONING_PUBLIC_KEY` for the nodes. Azure requires
these public keys even though the router disables SSH and Talos does not use
the key for SSH. Use canonical Ed25519 public keys, not personal login keys;
keep each value stable for the VM lifetime. The repository can generate a
public-only key with `go run ./cmd/router-provisioning-key`.

A tailnet administrator must approve the advertised routes and restrict
grants. Router SNAT makes authorized clients appear as the router to Azure.
Azure Run Command is a privileged recovery path requiring a working VM agent.

## 5. Configure and run the workflow

In the protected GitHub `lab` environment, set these variables:

- `AZURE_STORAGE_ACCOUNT`, `AZURE_KEY_VAULT_NAME`, `AZURE_CLIENT_ID`,
  `AZURE_TENANT_ID`, and `AZURE_SUBSCRIPTION_ID`
- `TAILSCALE_ROUTER_CLIENT_ID`, `TAILSCALE_ROUTER_AUDIENCE`,
  `AZURE_ROUTER_PROVISIONING_PUBLIC_KEY`, and
  `AZURE_TALOS_PROVISIONING_PUBLIC_KEY`

Set `PULUMI_CONFIG_PASSPHRASE`, `LAB_CONFIG_JSON`,
`PULUMI_BOOTSTRAP_CONFIG`, `PULUMI_INFRASTRUCTURE_CONFIG`,
`PULUMI_MANAGEMENT_CONFIG`, and `PULUMI_TALOS_CONFIG` as environment secrets.
The Pulumi secrets contain the complete corresponding `Pulumi.dev.yaml` files,
including secrets-provider metadata; `LAB_CONFIG_JSON` contains the reviewed
JSON file. Upload from protected files through standard input, for example:

```sh
gh secret set PULUMI_TALOS_CONFIG --env lab --repo <owner/repository> < infra/talos/Pulumi.dev.yaml
```

Update the protected secrets when their source files change, and keep
independent backups: GitHub secrets cannot be read back. The workflow uses
Azure CLI credentials for Pulumi's Blob backend and Key Vault provider.

Review the configuration and code before approving **Deploy foundation**.
The workflow previews and then applies automatically within the same approved
job; there is no separate approval between preview and apply. A normal run
updates bootstrap, infrastructure, management, and the configured Talos
stack. When suspended after teardown, a manual run creates only the cluster
after checking the prior cluster is absent. See
[cluster lifecycle](cluster-teardown.md) and [cluster access](cluster-access.md).
