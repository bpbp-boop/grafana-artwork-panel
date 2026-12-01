// Package plugin exposes the Grafana app backend resource API.
package plugin

import (
	"context"
	"fmt"
	"sync"

	"github.com/boden/grafana-artwork-panel/internal/providerbundle"
	"github.com/boden/grafana-artwork-panel/pkg/catalog"
	"github.com/boden/grafana-artwork-panel/pkg/imageproxy"
	"github.com/boden/grafana-artwork-panel/pkg/providers"
	"github.com/grafana/grafana-plugin-sdk-go/backend"
)

const Version = "0.1.0"
const PluginID = "boden-artwork-app"

type App struct {
	registry    *providers.Registry
	catalog     *catalog.Service
	mu          sync.Mutex
	proxy       *imageproxy.Proxy
	proxyConfig string
}

func NewApp() (*App, error) {
	registry, err := providerbundle.NewRegistry()
	if err != nil {
		return nil, err
	}
	service := catalog.New(registry)
	return &App{registry: registry, catalog: service}, nil
}
func (a *App) imageProxy(config Config) (*imageproxy.Proxy, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.proxy != nil && a.proxyConfig == config.fingerprint {
		return a.proxy, nil
	}
	proxy, err := imageproxy.New(a.catalog, imageproxy.Options{CacheBytes: config.ImageCacheBytes, MaxResponseBytes: config.MaxImageBytes, AllowedHosts: providerbundle.ImageHosts()})
	if err != nil {
		return nil, err
	}
	a.proxy = proxy
	a.proxyConfig = config.fingerprint
	return proxy, nil
}
func (a *App) CheckHealth(_ context.Context, request *backend.CheckHealthRequest) (*backend.CheckHealthResult, error) {
	config, err := ParseConfig(request.PluginContext.AppInstanceSettings)
	if err != nil {
		return &backend.CheckHealthResult{Status: backend.HealthStatusError, Message: err.Error()}, nil
	}
	if _, err := a.imageProxy(config); err != nil {
		return nil, fmt.Errorf("initialize image proxy: %w", err)
	}
	return &backend.CheckHealthResult{Status: backend.HealthStatusOk, Message: "Artwork backend is ready"}, nil
}
