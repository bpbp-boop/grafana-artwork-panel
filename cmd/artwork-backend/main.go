package main

import (
	"os"

	"github.com/boden/grafana-artwork-panel/pkg/plugin"
	"github.com/grafana/grafana-plugin-sdk-go/backend"
	"github.com/grafana/grafana-plugin-sdk-go/backend/log"
)

func main() {
	app, err := plugin.NewApp()
	if err != nil {
		log.DefaultLogger.Error("failed to initialize artwork backend", "error", err)
		os.Exit(1)
	}
	if err := backend.Serve(backend.ServeOpts{CallResourceHandler: app, CheckHealthHandler: app}); err != nil {
		log.DefaultLogger.Error("artwork backend stopped", "error", err)
		os.Exit(1)
	}
}
