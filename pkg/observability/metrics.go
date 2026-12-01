// Package observability owns the plugin's bounded-cardinality Prometheus metrics.
package observability

import (
	"time"

	"github.com/prometheus/client_golang/prometheus"
)

const namespace = "grafana_artwork"

var (
	providerRequests = prometheus.NewCounterVec(prometheus.CounterOpts{
		Namespace: namespace,
		Name:      "provider_requests_total",
		Help:      "Provider operations and upstream HTTP requests by outcome.",
	}, []string{"provider", "operation", "status"})
	providerDuration = prometheus.NewHistogramVec(prometheus.HistogramOpts{
		Namespace: namespace,
		Name:      "provider_request_duration_seconds",
		Help:      "Provider operation and upstream HTTP request duration.",
		Buckets:   prometheus.DefBuckets,
	}, []string{"provider", "operation"})
	providerRateLimitWait = prometheus.NewHistogramVec(prometheus.HistogramOpts{
		Namespace: namespace,
		Name:      "provider_rate_limit_wait_seconds",
		Help:      "Time spent waiting for provider rate-limit capacity.",
		Buckets:   []float64{0.0001, 0.001, 0.01, 0.05, 0.1, 0.25, 0.5, 1, 2, 5},
	}, []string{"provider", "layer"})
	providerCircuitState = prometheus.NewGaugeVec(prometheus.GaugeOpts{
		Namespace: namespace,
		Name:      "provider_circuit_state",
		Help:      "Provider circuit-breaker state as a one-hot gauge.",
	}, []string{"provider", "state"})
	cacheOperations = prometheus.NewCounterVec(prometheus.CounterOpts{
		Namespace: namespace,
		Name:      "cache_operations_total",
		Help:      "Cache hits, misses, evictions, and rejected entries.",
	}, []string{"cache", "result"})
	catalogBuildDuration = prometheus.NewHistogramVec(prometheus.HistogramOpts{
		Namespace: namespace,
		Name:      "catalog_build_duration_seconds",
		Help:      "Catalog build duration by outcome.",
		Buckets:   []float64{0.01, 0.05, 0.1, 0.25, 0.5, 1, 2, 5, 10, 30, 60, 120},
	}, []string{"status"})
	catalogCandidates = prometheus.NewGaugeVec(prometheus.GaugeOpts{
		Namespace: namespace,
		Name:      "catalog_candidates",
		Help:      "Candidates in the most recently completed catalog by provider.",
	}, []string{"provider"})
	imageProxyBytes = prometheus.NewCounterVec(prometheus.CounterOpts{
		Namespace: namespace,
		Name:      "image_proxy_bytes_total",
		Help:      "Image bytes successfully returned from upstream providers.",
	}, []string{"provider"})
	imageProxyFailures = prometheus.NewCounterVec(prometheus.CounterOpts{
		Namespace: namespace,
		Name:      "image_proxy_failures_total",
		Help:      "Image proxy failures by bounded failure class.",
	}, []string{"provider", "reason"})
	quarantinedCandidates = prometheus.NewCounterVec(prometheus.CounterOpts{
		Namespace: namespace,
		Name:      "quarantined_candidates_total",
		Help:      "Candidates reported unusable for the current rotation cycle.",
	}, []string{"provider"})
)

func init() {
	prometheus.MustRegister(
		providerRequests,
		providerDuration,
		providerRateLimitWait,
		providerCircuitState,
		cacheOperations,
		catalogBuildDuration,
		catalogCandidates,
		imageProxyBytes,
		imageProxyFailures,
		quarantinedCandidates,
	)
}

func ObserveProviderRequest(provider, operation, status string, duration time.Duration) {
	providerRequests.WithLabelValues(provider, operation, status).Inc()
	providerDuration.WithLabelValues(provider, operation).Observe(duration.Seconds())
}

func ObserveRateLimitWait(provider, layer string, duration time.Duration) {
	providerRateLimitWait.WithLabelValues(provider, layer).Observe(duration.Seconds())
}

func SetCircuitState(provider, state string) {
	for _, candidate := range []string{"closed", "open", "half-open"} {
		value := 0.0
		if candidate == state {
			value = 1
		}
		providerCircuitState.WithLabelValues(provider, candidate).Set(value)
	}
}

func Initialize(providers []string) {
	for _, provider := range providers {
		SetCircuitState(provider, "closed")
		SetCatalogCandidates(provider, 0)
		providerRequests.WithLabelValues(provider, "http", "success").Add(0)
		providerDuration.WithLabelValues(provider, "http")
		providerRateLimitWait.WithLabelValues(provider, "http")
		imageProxyBytes.WithLabelValues(provider).Add(0)
		imageProxyFailures.WithLabelValues(provider, "transport").Add(0)
		quarantinedCandidates.WithLabelValues(provider).Add(0)
	}
	for _, cache := range []string{"metadata", "snapshot", "image"} {
		cacheOperations.WithLabelValues(cache, "hit").Add(0)
	}
	catalogBuildDuration.WithLabelValues("success")
	catalogBuildDuration.WithLabelValues("error")
}
func ObserveCache(cache, result string) { cacheOperations.WithLabelValues(cache, result).Inc() }
func ObserveCacheN(cache, result string, count uint64) {
	cacheOperations.WithLabelValues(cache, result).Add(float64(count))
}

func ObserveCatalogBuild(duration time.Duration, err error, counts map[string]int) {
	status := "success"
	if err != nil {
		status = "error"
	}
	catalogBuildDuration.WithLabelValues(status).Observe(duration.Seconds())
	for provider, count := range counts {
		catalogCandidates.WithLabelValues(provider).Set(float64(count))
	}
}

func SetCatalogCandidates(provider string, count int) {
	catalogCandidates.WithLabelValues(provider).Set(float64(count))
}

func ObserveImageBytes(provider string, count int) {
	imageProxyBytes.WithLabelValues(provider).Add(float64(count))
}

func ObserveImageFailure(provider, reason string) {
	imageProxyFailures.WithLabelValues(provider, reason).Inc()
}

func ObserveQuarantine(provider string) { quarantinedCandidates.WithLabelValues(provider).Inc() }
