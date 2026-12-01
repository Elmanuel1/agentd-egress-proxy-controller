# agentd-egress-proxy-controller
Runs stock iron-proxy egress proxies per workspace and environment for agentd Cloud

## Quickstart

Needs Go 1.27 (`go.mod` names the toolchain; with `GOTOOLCHAIN=auto` an older `go` fetches it).

```bash
go build ./...
go test -race ./...
AWS_REGION=ca-central-1 go run ./cmd/agentd-egress-proxy-controller
```

The controller reads its configuration from environment variables, logs one JSON line to stderr and exits. It exits
with status 1 when the configuration is invalid.

## Configuration

| Variable | Required | Default | Meaning |
|---|---|---|---|
| `AWS_REGION` | yes | none | The AWS region the controller runs in. The controller refuses to start without it: the region is never guessed, because EKS Auto Mode pods cannot reach IMDS. |
| `AGENTD_EPC_SECRETS_REGION` | no | `AWS_REGION` | The region of agentd's credential secrets in AWS Secrets Manager, written into each proxy's secret sources. |

## Checks

The `go` workflow runs on every pull request: `gofmt`, `go mod tidy` (fails when it changes `go.mod` or `go.sum`),
`go vet`, `go test -race` and `golangci-lint` (settings in `.golangci.yml`). The `e2e` workflow runs the kind demo.

## Layout

- `cmd/agentd-egress-proxy-controller/`: the controller's entry point.
- `internal/config/`: settings from environment variables.
- `deploy/observability/`: the OpenTelemetry Collector that receives the proxies' OTLP audit records and turns them into request metrics, with its own CA.
- `deploy/demo/`: hand-written manifests for what the controller writes for one workspace and environment, run end to end on a local kind cluster by `deploy/demo/up.sh` and by the `e2e` workflow. See [deploy/demo/README.md](deploy/demo/README.md).
