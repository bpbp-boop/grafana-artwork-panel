package providerbundle

import (
	"fmt"
	"io/fs"
	"sort"

	appdata "github.com/boden/grafana-artwork-panel/data"
	"github.com/boden/grafana-artwork-panel/pkg/providers"
	"github.com/boden/grafana-artwork-panel/pkg/providers/artic"
	"github.com/boden/grafana-artwork-panel/pkg/providers/catalogpack"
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
	"upload.wikimedia.org",
	"api.nga.gov",
	"content.ngv.vic.gov.au",
}

// NewRegistry constructs the built-in live museum adapters and embedded
// offline-indexed catalog packs used by the Grafana backend.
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
	adapters := []providers.Provider{
		clevelandProvider,
		smkProvider,
		articProvider,
		metProvider,
		vamProvider,
	}

	packFiles, err := fs.Glob(appdata.Files, "packs/*.json.gz")
	if err != nil {
		return nil, fmt.Errorf("list embedded catalog packs: %w", err)
	}
	sort.Strings(packFiles)
	for _, packPath := range packFiles {
		raw, readErr := appdata.Files.ReadFile(packPath)
		if readErr != nil {
			return nil, fmt.Errorf("read embedded pack %q: %w", packPath, readErr)
		}
		packAdapter, loadErr := catalogpack.LoadGzip(raw)
		if loadErr != nil {
			return nil, fmt.Errorf("load embedded pack %q: %w", packPath, loadErr)
		}
		adapters = append(adapters, packAdapter)
	}

	return providers.NewRegistry(adapters...)
}

// ImageHosts returns the production allowlist for provider image downloads.
func ImageHosts() []string {
	return append([]string(nil), imageHosts...)
}
