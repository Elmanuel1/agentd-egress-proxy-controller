// Package telemetry holds the controller's OTLP metric instruments. It reads the meter provider it is given and
// picks no backend.
package telemetry

import (
	"context"
	"errors"
	"time"

	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/metric"
)

const meterName = "github.com/Elmanuel1/agentd-egress-proxy-controller"

// Endpoints records the outcomes of the session-token and tenant-config endpoints and the latency of the
// controller's calls to agentd.
type Endpoints struct {
	sessionTokens metric.Int64Counter
	tenantConfigs metric.Int64Counter
	agentdCalls   metric.Float64Histogram
}

func NewEndpoints(provider metric.MeterProvider) (*Endpoints, error) {
	meter := provider.Meter(meterName)
	sessionTokens, errTokens := meter.Int64Counter("session_tokens",
		metric.WithDescription("Session token requests by outcome."))
	tenantConfigs, errConfigs := meter.Int64Counter("tenant_configs",
		metric.WithDescription("Tenant config requests from pair proxies by outcome."))
	agentdCalls, errCalls := meter.Float64Histogram("agentd_request_duration",
		metric.WithDescription("Duration of the controller's GET /v1/sessions/{id} calls to agentd by result."),
		metric.WithUnit("s"))
	if err := errors.Join(errTokens, errConfigs, errCalls); err != nil {
		return nil, err
	}
	return &Endpoints{sessionTokens: sessionTokens, tenantConfigs: tenantConfigs, agentdCalls: agentdCalls}, nil
}

func (e *Endpoints) SessionToken(ctx context.Context, outcome string) {
	e.sessionTokens.Add(ctx, 1, metric.WithAttributes(attribute.String("outcome", outcome)))
}

func (e *Endpoints) TenantConfig(ctx context.Context, outcome string) {
	e.tenantConfigs.Add(ctx, 1, metric.WithAttributes(attribute.String("outcome", outcome)))
}

func (e *Endpoints) AgentdCall(ctx context.Context, result string, took time.Duration) {
	e.agentdCalls.Record(ctx, took.Seconds(), metric.WithAttributes(attribute.String("result", result)))
}
