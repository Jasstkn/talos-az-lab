# talos-az-lab

A private Talos Kubernetes lab on Azure, managed with Pulumi and Go. It uses
one control plane, two workers, Flannel, and a Tailscale subnet router for
private administrative access.

## Local development

Install Go 1.27.5+ and Pulumi 3.282.0. Tests do not require Azure credentials.

```sh
make test lint build validate
make scan
```

Copy `config/lab.example.json` to an untracked file, replace the example
network ranges with ranges appropriate for your environment, and validate it:

```sh
go run ./cmd/lab validate -config path/to/lab.json
```

The validator only knows the routes supplied in the file. Check your actual
Azure, home, VPN, and tailnet routes separately.

## Deployment and operations

Azure resources incur charges. Review [prerequisites](docs/prerequisites.md)
and [architecture](docs/architecture.md), then follow the one-time
[foundation setup](docs/bootstrap.md). Cluster deployment and recreation
use the protected **Deploy foundation** GitHub Actions workflow.

- [Connect to the cluster](docs/cluster-access.md)
- [Delete or recreate the cluster](docs/cluster-teardown.md)
- [Azure-side etcd bootstrap](docs/azure-bootstrap-design.md)
- [Talos first boot](docs/talos-bootstrap.md)
- [Security](docs/security.md) and [recovery](docs/recovery.md)

To limit costs, the lab uses an Azure Load Balancer for node egress instead
of a NAT Gateway. Bootstrap uses a separate subnet; see its
[egress constraints](docs/azure-bootstrap-design.md).
Keep credentials, state, and local configuration out of Git and logs.
