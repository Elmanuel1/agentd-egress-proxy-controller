# agentd-egress-proxy-controller
Runs stock iron-proxy egress proxies per workspace and environment for agentd Cloud

## Layout

- `deploy/observability/`: the OpenTelemetry Collector that receives the proxies' OTLP audit records and turns them into request metrics, with its own CA.
- `deploy/demo/`: hand-written manifests for what the controller writes for one workspace and environment, run end to end on a local kind cluster by `deploy/demo/up.sh` and by the `e2e` workflow. See [deploy/demo/README.md](deploy/demo/README.md).
