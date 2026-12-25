# Architecture

The lab runs a single Talos control plane and two workers on private Azure
VMs. Talos configures Flannel, NetworkPolicy enforcement, and kube-proxy.
This is a single-control-plane lab, not a highly available cluster.

```text
Operator device -- Tailscale --> subnet router --> Talos and Kubernetes APIs
GitHub Actions -- OIDC --> Azure and Pulumi state
Azure Deployment Script -- private subnet --> Talos etcd bootstrap
Private nodes -- Azure Load Balancer outbound SNAT --> internet
```

The load balancer has no inbound rules. The router uses subnet-route SNAT, so
the node NSG sees the router's IP rather than individual client identities.
Restrict tailnet grants as well as Azure permissions.

## Pulumi projects

| Project | Responsibility |
| --- | --- |
| `infra/bootstrap` | Protected state account and containers, Key Vault and keys, subscription budget, and GitHub deployment identity. |
| `infra/infrastructure` | Lab resource group, network, node NICs, outbound load balancer, image cache, and Azure bootstrap resources. |
| `infra/management` | Router identity and optional private Tailscale router VM. |
| `infra/talos` | Persistent machine secrets, Talos VMs, and etcd bootstrap deployment. |

Each stack has a separate Blob backend container. Bootstrap uses a passphrase
secrets provider; other stacks use separate Key Vault keys. Pulumi encrypts
marked secrets, not the entire state file.

`sdks/talos` contains Go bindings generated with Pulumi's Terraform provider
bridge for the pinned official Talos provider. The repository's `go.mod` uses
this local SDK.

## Cluster creation

The deployment workflow stages the public, version-pinned Talos VHD, generates
machine configuration from protected cluster secrets, and supplies it to the
VMs as Azure custom data. Azure administrators with sufficient VM read access
can access that data; Azure custom data cannot be updated in place.

For Azure-side bootstrap, the workflow creates a Deployment Script in a
dedicated subnet. The script reaches the private Talos API and records durable
bootstrap markers. The GitHub runner does not join the tailnet or connect to
the cluster API. See [Azure-side bootstrap](azure-bootstrap-design.md) for
the identity, network boundaries, and recovery safeguards.

Cluster-only teardown preserves the router and shared infrastructure.
See [cluster lifecycle](cluster-teardown.md) for its destructive scope.
