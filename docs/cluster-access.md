# Access through the temporary router

The reference cluster currently uses a temporary Tailscale subnet router.
This is operator access, not a GitHub runner connection. The Tailscale Operator
and restrictive grants have not yet been verified; the router uses SNAT, so
the node NSG sees the router rather than the individual client.

## Prerequisites

- Connect a trusted device to the correct tailnet. A tailnet administrator
  must approve the router's advertised node-subnet route and grant the device
  access to the control plane on TCP 50000 (Talos) and 6443 (Kubernetes).
  Check all applicable grants; a broad grant can override an intended
  restriction. Enable subnet-route acceptance on the client where required.
- Use a trusted operator identity with access to the Talos Pulumi state and
  its Key Vault secrets key. The Talos stack must already be bootstrapped.
- Install compatible, version-pinned `talosctl`, `kubectl`, Pulumi and Azure
  CLI clients. Authenticate to Azure and select the intended subscription.

## Obtain a kubeconfig

The Talos configuration and resulting kubeconfig grant administrative access.
Use a private directory on encrypted storage, never commit the files or print
them in logs, and remove them when no longer needed. The following creates a
new directory rather than overwriting an existing kubeconfig:

```sh
umask 077
access_dir="$(mktemp -d "${TMPDIR:-/tmp}/talos-access.XXXXXXXX")"
export AZURE_STORAGE_ACCOUNT="<state-storage-account>"
(
  cd infra/talos
  pulumi login azblob://talos
  pulumi stack select dev
  pulumi stack output talosconfig --show-secrets > "$access_dir/talosconfig"
)
export TALOSCONFIG="$access_dir/talosconfig"
CONTROL_PLANE_IP="<control-plane-private-ip>"
talosctl --nodes "$CONTROL_PLANE_IP" kubeconfig --merge=false "$access_dir/kubeconfig"
export KUBECONFIG="$access_dir/kubeconfig"
kubectl get nodes -o wide
kubectl -n kube-system get pods
```

Run this from the repository root with the Talos stack configuration and
Azure credentials in place. Replace the placeholders with the actual state
account and control-plane address from your reviewed lab configuration. The
stack's exported Talos configuration already specifies the private endpoint.
Pulumi backend selection changes locally when `pulumi login` is run.

If access fails, first check tailnet connectivity, the approved route and
grants, then the Azure router, effective node NSG rules and private endpoint.
Do not open the Kubernetes or Talos API to the public internet as a workaround.
Do not remove the temporary router until a replacement private path and its
authorization have been tested.
