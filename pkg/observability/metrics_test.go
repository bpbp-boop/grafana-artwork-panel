package observability

import (
	"testing"
	"time"

	"github.com/prometheus/client_golang/prometheus"
)

func TestArtworkMetricFamiliesArePrometheusGatherable(t *testing.T) {
	ObserveProviderRequest("met", "http", "success", 10*time.Millisecond)
	ObserveRateLimitWait("met", "http", time.Millisecond)
	SetCircuitState("met", "closed")
	ObserveCache("image", "hit")
	ObserveCacheN("image", "eviction", 2)
	ObserveCatalogBuild(20*time.Millisecond, nil, map[string]int{"met": 12})
	ObserveImageBytes("met", 1024)
	ObserveImageFailure("met", "mime")
	ObserveQuarantine("met")
	families, err := prometheus.DefaultGatherer.Gather()
	if err != nil {
		t.Fatal(err)
	}
	found := make(map[string]bool, len(families))
	for _, family := range families {
		found[family.GetName()] = true
	}
	for _, name := range []string{
		"grafana_artwork_provider_requests_total",
		"grafana_artwork_provider_request_duration_seconds",
		"grafana_artwork_provider_rate_limit_wait_seconds",
		"grafana_artwork_provider_circuit_state",
		"grafana_artwork_cache_operations_total",
		"grafana_artwork_catalog_build_duration_seconds",
		"grafana_artwork_catalog_candidates",
		"grafana_artwork_image_proxy_bytes_total",
		"grafana_artwork_image_proxy_failures_total",
		"grafana_artwork_quarantined_candidates_total",
	} {
		if !found[name] {
			t.Errorf("metric family %q was not gathered", name)
		}
	}
}
