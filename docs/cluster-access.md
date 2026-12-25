# Connect to the cluster

The Tailscale subnet router provides a private path from an authorized device
to the Talos and Kubernetes APIs. It does not provide Talos credentials. The
router uses SNAT, so restrict tailnet grants as well as Azure network rules.

## Prerequisites

- Connect a trusted device to the tailnet and accept subnet routes if needed.
  A tailnet administrator must approve the router's advertised routes and
  allow TCP 50000 (Talos) and 6443 (Kubernetes) to the control plane.
- Install compatible `talosctl` and `kubectl` clients.
- Obtain an authorized `talosconfig`. To retrieve the Pulumi-managed admin
  configuration, also install Pulumi, Azure CLI, and GitHub CLI. Use an Azure
  identity with access to the Talos state container and its Key Vault secrets
  key, and a GitHub identity that can read the `lab` environment variables.

## Get a kubeconfig with talosctl

If you already have an authorized `talosconfig`, point `TALOSCONFIG` at it
and run the following from the connected device. The router forwards the
connection to the private control-plane address.

```sh
export TALOSCONFIG="/path/to/protected/talosconfig"
CONTROL_PLANE_IP="<control-plane-private-ip>"
umask 077
access_dir="$(mktemp -d "${TMPDIR:-/tmp}/talos-access.XXXXXXXX")"
talosctl --nodes "$CONTROL_PLANE_IP" kubeconfig --merge=false "$access_dir/kubeconfig"
export KUBECONFIG="$access_dir/kubeconfig"
kubectl get nodes
kubectl -n kube-system get pods
```

The Talos configuration must contain a reachable private endpoint and valid
credentials. The `--merge=false` flag avoids modifying an existing kubeconfig.

## Retrieve the Talos configuration

From the repository root, authenticate to Azure and GitHub, and select the
intended Azure subscription:

```sh
umask 077
access_dir="$(mktemp -d "${TMPDIR:-/tmp}/talos-access.XXXXXXXX")"
AZURE_STORAGE_ACCOUNT="$(gh variable get AZURE_STORAGE_ACCOUNT --env lab)"
export AZURE_STORAGE_ACCOUNT
(
  cd infra/talos
  pulumi login azblob://talos
  pulumi stack select dev
  pulumi stack output talosconfig --show-secrets > "$access_dir/talosconfig"
)
export TALOSCONFIG="$access_dir/talosconfig"
```

Then run the `talosctl kubeconfig` command above, using the same private
directory if desired. `pulumi login` changes the selected backend for the
local Pulumi user.

Both files grant administrative access. Keep them on protected storage, out of
Git, logs, and artifacts, and remove them when finished. If access fails, check
the tailnet route and grants, router, effective NSG rules, and endpoint. Do not
expose either API to the public internet as a workaround.
