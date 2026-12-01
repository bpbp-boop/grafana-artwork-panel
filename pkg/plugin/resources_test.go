package plugin

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/boden/grafana-artwork-panel/pkg/artwork"
	"github.com/grafana/grafana-plugin-sdk-go/backend"
)

func TestHealthAndCapabilitiesResources(t *testing.T) {
	app, err := NewApp()
	if err != nil {
		t.Fatal(err)
	}
	settings := &backend.AppInstanceSettings{JSONData: json.RawMessage(`{"enabledProviders":["cleveland","artic"],"imageCacheMiB":64}`), DecryptedSecureJSONData: map[string]string{"optionalApiKey": "never-return-this"}}
	for _, path := range []string{"/resources/health", "/resources/capabilities"} {
		var response *backend.CallResourceResponse
		err := app.CallResource(context.Background(), &backend.CallResourceRequest{Method: http.MethodGet, Path: path, URL: "https://grafana.example/subpath/api/plugins/boden-artwork-app/resources" + path, PluginContext: backend.PluginContext{AppInstanceSettings: settings}}, backend.CallResourceResponseSenderFunc(func(value *backend.CallResourceResponse) error { response = value; return nil }))
		if err != nil {
			t.Fatal(err)
		}
		if response == nil || response.Status != http.StatusOK {
			t.Fatalf("%s returned %#v", path, response)
		}
		if strings.Contains(string(response.Body), "never-return-this") {
			t.Fatal("secure configuration leaked into a resource response")
		}
		var payload struct {
			Providers []map[string]any `json:"providers"`
		}
		if err := json.Unmarshal(response.Body, &payload); err != nil {
			t.Fatal(err)
		}
		if len(payload.Providers) == 0 {
			t.Fatalf("%s returned no providers", path)
		}
		if path == "/resources/health" {
			if payload.Providers[0]["provider"] == nil || payload.Providers[0]["status"] != "healthy" {
				t.Fatalf("health response does not match frontend contract: %v", payload.Providers[0])
			}
		} else if payload.Providers[0]["name"] == nil || payload.Providers[0]["supports"] == nil {
			t.Fatalf("capabilities response does not match frontend contract: %v", payload.Providers[0])
		}
	}
}

func TestCatalogResponseMatchesFrontendContract(t *testing.T) {
	snapshot := &artwork.Snapshot{
		ID:               "snapshot",
		CandidateKeys:    []string{"met:1"},
		CountsByProvider: map[string]int{"met": 1},
	}
	response := catalogResponse(snapshot)
	if response["count"] != 1 {
		t.Fatalf("catalog count is %#v", response["count"])
	}
	keys, ok := response["keys"].([]string)
	if !ok || len(keys) != 1 || keys[0] != "met:1" {
		t.Fatalf("catalog keys are %#v", response["keys"])
	}
	if counts, ok := response["providerCounts"].(map[string]int); !ok || counts["met"] != 1 {
		t.Fatalf("provider counts are %#v", response["providerCounts"])
	}
}

func TestResourceRejectsUnsafeInputs(t *testing.T) {
	app, err := NewApp()
	if err != nil {
		t.Fatal(err)
	}
	var response *backend.CallResourceResponse
	err = app.CallResource(context.Background(), &backend.CallResourceRequest{Method: http.MethodGet, Path: "/resources/images/met/1", URL: "https://grafana.example/resources/images/met/1?width=99999", PluginContext: backend.PluginContext{}}, backend.CallResourceResponseSenderFunc(func(value *backend.CallResourceResponse) error { response = value; return nil }))
	if err != nil {
		t.Fatal(err)
	}
	if response == nil || response.Status != http.StatusBadRequest {
		t.Fatalf("unsafe image size returned %#v", response)
	}
}

func TestCollectMetricsReturnsPrometheusPayload(t *testing.T) {
	app, err := NewApp()
	if err != nil {
		t.Fatal(err)
	}
	result, err := app.CollectMetrics(context.Background(), &backend.CollectMetricsRequest{})
	if err != nil {
		t.Fatal(err)
	}
	payload := string(result.PrometheusMetrics)
	for _, metric := range []string{
		"grafana_artwork_provider_circuit_state",
		"grafana_artwork_provider_requests_total",
		"grafana_artwork_cache_operations_total",
		"grafana_artwork_catalog_candidates",
		"grafana_artwork_quarantined_candidates_total",
	} {
		if !strings.Contains(payload, metric) {
			t.Errorf("Prometheus payload is missing %q", metric)
		}
	}
}
