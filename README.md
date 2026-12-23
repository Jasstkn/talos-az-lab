# talos-az-lab

Private Talos Kubernetes lab on Azure, using Pulumi and Go. The intended
cluster has one control plane, two workers, Cilium and private Tailscale
access; Azure Load Balancer provides outbound-only SNAT.

**Status: working reference cluster.** As of 2026-12-23, three Talos nodes
are Ready with Cilium; cross-node traffic, DNS and Services were verified.
Private access currently uses the [temporary Tailscale router](docs/cluster-access.md)
and an admin kubeconfig. The Tailscale Operator and scoped grants are not yet
implemented or verified. Talos machine configuration is delivered as
Azure custom data on first boot; privileged Azure readers can access it. Etcd
bootstrap is separately gated. The [Azure-side automation](docs/azure-bootstrap-design.md)
was verified on an isolated fresh cluster without a NAT gateway. It still
requires access to Azure management, and Microsoft's documented ACI outbound
configuration requires NAT; this no-NAT path is experimental. The GitHub
runner has no private cluster network access. The reference cluster retains
its existing bootstrap resource.
The [implementation plan and blockers](docs/architecture.md) and expected
costs must be reviewed before any Azure deployment.

## Run locally

Install Go 1.27.5 or newer and Pulumi 3.282.0; see
[prerequisites](docs/prerequisites.md). No Azure account is needed for tests.

```sh
make test lint build validate
make scan
```

Copy `config/lab.example.json` to an untracked local file and adjust every
network range against your actual home, Azure and tailnet routes. Validate it
with `go run ./cmd/lab validate -config path/to/lab.json`. Validation cannot
discover your network inventory or Azure quotas.

To deploy the foundation or enable Talos nodes, first obtain explicit
architecture and spending approval, complete the manual prerequisites and
follow [bootstrap](docs/bootstrap.md). Talos VMs additionally require
`lab:enableTalosNodes=true`, a public provisioning key and a reviewed
deployment. The nodes receive secret machine configuration at creation and
cannot update Azure custom data in place. Do not use examples as
production-ready configuration.

Other documentation: [security](docs/security.md), [recovery](docs/recovery.md),
[architecture](docs/architecture.md) and the
[Talos first-boot design and limitations](docs/talos-bootstrap.md). See
[Cilium platform](docs/cilium.md) for its prerequisites and limitations. The
manual [cluster-only teardown](docs/cluster-teardown.md) preserves the router
and shared infrastructure; a fresh cluster requires Azure-side bootstrap
prerequisites and a new Cilium installation.
