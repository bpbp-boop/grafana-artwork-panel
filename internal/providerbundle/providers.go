package providerbundle

import (
	"github.com/boden/grafana-artwork-panel/pkg/providers"
	"github.com/boden/grafana-artwork-panel/pkg/providers/artic"
	"github.com/boden/grafana-artwork-panel/pkg/providers/cleveland"
	"github.com/boden/grafana-artwork-panel/pkg/providers/met"
	"github.com/boden/grafana-artwork-panel/pkg/providers/smk"
	"github.com/boden/grafana-artwork-panel/pkg/providers/vam"
)

var imageHosts = []string{
	"openaccess-cdn.clevelandart.org",
	"iip.smk.dk",
	"www.artic.edu",
	"images.metmuseum.org",
	"framemark.vam.ac.uk",
}

// NewRegistry constructs the five default adapters used by the Grafana backend.
func NewRegistry() (*providers.Registry, error) {
	clevelandProvider, err := cleveland.New()
	if err != nil {
		return nil, err
	}
	smkProvider, err := smk.New()
	if err != nil {
		return nil, err
	}
	articProvider, err := artic.New()
	if err != nil {
		return nil, err
	}
	metProvider, err := met.New()
	if err != nil {
		return nil, err
	}
	vamProvider, err := vam.New()
	if err != nil {
		return nil, err
	}
	return providers.NewRegistry(clevelandProvider, smkProvider, articProvider, metProvider, vamProvider)
}

// ImageHosts returns the production allowlist for provider image downloads.
func ImageHosts() []string {
	return append([]string(nil), imageHosts...)
}
