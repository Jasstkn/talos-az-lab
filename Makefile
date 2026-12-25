.PHONY: test fmt lint build validate scan cluster-access

TALOS_CONFIG_PATH ?= .local/talosconfig
export TALOS_CONFIG_PATH KUBECONFIG_PATH

test:
	go test -race -count=1 -cover ./...

fmt:
	gofmt -w cmd internal infra

lint:
	@test -z "$$(gofmt -l cmd internal infra)" || (gofmt -l cmd internal infra; exit 1)
	go vet ./...

build:
	go build ./...

validate:
	go run ./cmd/lab validate -config config/lab.example.json

scan:
	go run golang.org/x/vuln/cmd/govulncheck@v1.11.0 ./...

cluster-access:
	@umask 077; go run ./cmd/cluster-access
