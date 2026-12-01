package plugin

import (
	"bytes"
	"context"
	"fmt"

	"github.com/grafana/grafana-plugin-sdk-go/backend"
	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/common/expfmt"
)

var _ backend.CollectMetricsHandler = (*App)(nil)

// CollectMetrics returns the same Prometheus registry that backend.Serve exposes
// through Grafana's diagnostics service.
func (a *App) CollectMetrics(_ context.Context, _ *backend.CollectMetricsRequest) (*backend.CollectMetricsResult, error) {
	families, err := prometheus.DefaultGatherer.Gather()
	if err != nil {
		return nil, fmt.Errorf("gather artwork metrics: %w", err)
	}
	var output bytes.Buffer
	for _, family := range families {
		if _, err := expfmt.MetricFamilyToText(&output, family); err != nil {
			return nil, fmt.Errorf("encode artwork metrics: %w", err)
		}
	}
	return &backend.CollectMetricsResult{PrometheusMetrics: output.Bytes()}, nil
}
