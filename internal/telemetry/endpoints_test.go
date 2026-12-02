package telemetry

import (
	"context"
	"testing"
	"time"

	sdkmetric "go.opentelemetry.io/otel/sdk/metric"
	"go.opentelemetry.io/otel/sdk/metric/metricdata"
)

func TestEndpointsExportByOutcome(t *testing.T) {
	reader := sdkmetric.NewManualReader()
	e, err := NewEndpoints(sdkmetric.NewMeterProvider(sdkmetric.WithReader(reader)))
	if err != nil {
		t.Fatalf("NewEndpoints() error = %v", err)
	}
	ctx := context.Background()
	e.SessionToken(ctx, "issued")
	e.SessionToken(ctx, "issued")
	e.SessionToken(ctx, "forbidden")
	e.TenantConfig(ctx, "unchanged")
	e.AgentdCall(ctx, "ok", 120*time.Millisecond)

	var rm metricdata.ResourceMetrics
	if err := reader.Collect(ctx, &rm); err != nil {
		t.Fatal(err)
	}
	counts := map[string]int64{}
	var agentdCount uint64
	var agentdSum float64
	for _, scope := range rm.ScopeMetrics {
		for _, m := range scope.Metrics {
			switch data := m.Data.(type) {
			case metricdata.Sum[int64]:
				for _, p := range data.DataPoints {
					outcome, _ := p.Attributes.Value("outcome")
					counts[m.Name+"/"+outcome.AsString()] = p.Value
				}
			case metricdata.Histogram[float64]:
				if m.Name != "agentd_request_duration" || m.Unit != "s" {
					t.Errorf("histogram %s in %q", m.Name, m.Unit)
				}
				for _, p := range data.DataPoints {
					agentdCount, agentdSum = p.Count, p.Sum
				}
			}
		}
	}
	want := map[string]int64{"session_tokens/issued": 2, "session_tokens/forbidden": 1, "tenant_configs/unchanged": 1}
	for k, v := range want {
		if counts[k] != v {
			t.Errorf("%s = %d, want %d (all: %v)", k, counts[k], v, counts)
		}
	}
	if agentdCount != 1 || agentdSum < 0.119 || agentdSum > 0.121 {
		t.Errorf("agentd_request_duration count %d sum %f, want 1 and 0.12", agentdCount, agentdSum)
	}
}
