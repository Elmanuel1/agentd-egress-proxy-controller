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
| `AGENTD_EPC_TOKEN_KEYS` | no | none | Comma-separated `<id>:<hex>` entries, each hex a 32-byte Ed25519 seed. The first key signs session tokens; every key verifies, so a new key goes first and the old one stays until its tokens expire. The session-token and tenant-config endpoints need it. The controller refuses to start on a malformed entry, naming the variable and the entry's position, never its value. Logs show key ids only. |
| `AGENTD_EPC_AGENTD_URL` | with `AGENTD_EPC_TOKEN_KEYS` | none | agentd's base URL, `https` only, with no user, query or fragment. The controller refuses to start on any other form. |
| `AGENTD_EPC_AGENTD_CA_FILE` | with `AGENTD_EPC_TOKEN_KEYS` | none | A PEM file with the CA that signs agentd's certificate. The controller trusts that CA alone for agentd, and refuses to start when the file is missing or holds no certificate. |
| `AGENTD_EPC_SESSION_TOKEN_TTL` | no | `1h` | How long a session token lives, from `1m` to `24h` (iron-proxy refuses tokens that live longer). |

## Endpoints

A sandbox's relay trades its session's credentials for a session token, and the pair's iron-proxy, in tenancy mode,
asks the controller for that session's credentials. Each endpoint has its own TLS 1.3 port and serves only its own
route. The binary does not start these servers or an OTLP meter provider yet: they need the sandbox, proxy and
credential lookups that the Kubernetes caches provide.

| Port | Route | Caller | Answers |
|---|---|---|---|
| 8443 | `POST /v1/session-tokens` | the sandbox pod of the session, with `Authorization: Basic base64(<session id>:<work token>)` (RFC 7617) | 200 with `{"access_token", "issued_token_type", "token_type": "Bearer", "expires_in"}` (RFC 8693); 401 for missing or malformed credentials or a token agentd refuses; 403 when the caller is not the session's sandbox pod; 503 when agentd cannot answer. |
| 8444 | `POST /v1/tenant-config` | a pair's iron-proxy pod, with `Authorization: Bearer <pair proxy key>`, `X-Iron-Tenant-Token: <session token>` and `{"config_hash": "..."}` | 200 with the session's secrets entries and `rules` and `transforms` null, or only `config_hash` when it matches; 401 for an unknown proxy key or a pod that is not that pair's proxy; 403 for a token that fails its checks or a session with no live sandbox in the pair. |

The session token is an EdDSA JWT with header `kid`, and claims `iss` `agentd-epc`, `aud`
`<workspace id>/<environment id>`, `sub` the session id, `vaults` the session's vault ids, `iat`, `exp` and a
128-bit `jti`. The controller checks the work token with agentd's `GET /v1/sessions/{id}` under that token, never
following a redirect, and reuses a successful answer for 60 seconds per digest of session id and token. The tenant
config holds the session's vaults' unarchived `environment_variable` credentials in the pair's workspace, sorted
by credential id, so sessions with the same credentials share one iron-proxy pipeline.

## Signals

The endpoints record these OTLP metrics on the meter provider they are given and pick no backend. Thresholds for any backend:

| Metric | Attributes | Threshold |
|---|---|---|
| `session_tokens` | `outcome`: `issued`, `unauthenticated`, `forbidden`, `refused`, `unavailable`, `error` | `unavailable` or `error` above 0 for 5 minutes; `forbidden` above 0 for 15 minutes (a pod asking for another session's token) |
| `tenant_configs` | `outcome`: `served`, `unchanged`, `proxy_refused`, `tenant_refused`, `bad_request`, `unavailable`, `error` | `proxy_refused`, `unavailable` or `error` above 0 for 5 minutes |
| `agentd_request_duration` (seconds) | `result`: `ok`, `refused`, `error` | p99 above 0.3 s for 15 minutes; `error` above 0 for 5 minutes |

## Checks

The `go` workflow runs on every pull request: `gofmt`, `go mod tidy` (fails when it changes `go.mod` or `go.sum`),
`go vet`, `go test -race` and `golangci-lint` (settings in `.golangci.yml`). The `e2e` workflow runs the kind demo.

## Layout

- `cmd/agentd-egress-proxy-controller/`: the controller's entry point.
- `internal/config/`: settings from environment variables.
- `internal/tenanttoken/`: the signing key ring and the session token's signing and checks.
- `internal/agentd/`: the session read from agentd with a work token, and its 60-second cache.
- `internal/sessiontokens/`, `internal/tenantconfig/`: the two endpoints' handlers; `internal/endpoints/`: their TLS servers.
- `internal/model/`: the pair and sandbox types and the session id check; `internal/telemetry/`: the metric instruments.
- `deploy/observability/`: the OpenTelemetry Collector that receives the proxies' OTLP audit records and turns them into request metrics, with its own CA.
- `deploy/demo/`: hand-written manifests for what the controller writes for one workspace and environment, run end to end on a local kind cluster by `deploy/demo/up.sh` and by the `e2e` workflow. See [deploy/demo/README.md](deploy/demo/README.md).
