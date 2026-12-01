package plugin

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"sort"

	"github.com/boden/grafana-artwork-panel/pkg/artwork"
	"github.com/grafana/grafana-plugin-sdk-go/backend"
)

type publicConfig struct {
	EnabledProviders []string `json:"enabledProviders,omitempty"`
	ImageCacheMiB    int      `json:"imageCacheMiB,omitempty"`
	MaxImageMiB      int      `json:"maxImageMiB,omitempty"`
}
type Config struct {
	EnabledProviders []string
	ImageCacheBytes  int64
	MaxImageBytes    int64
	secureKeys       map[string]string
	fingerprint      string
}

func DefaultConfig() Config {
	return Config{EnabledProviders: append([]string(nil), artwork.DefaultProviders...), ImageCacheBytes: 256 << 20, MaxImageBytes: 25 << 20, secureKeys: map[string]string{}, fingerprint: "default"}
}
func ParseConfig(settings *backend.AppInstanceSettings) (Config, error) {
	config := DefaultConfig()
	if settings == nil {
		return config, nil
	}
	if len(settings.JSONData) > 0 {
		var raw publicConfig
		if err := json.Unmarshal(settings.JSONData, &raw); err != nil {
			return Config{}, fmt.Errorf("invalid app configuration")
		}
		if len(raw.EnabledProviders) > 0 {
			config.EnabledProviders = uniqueSorted(raw.EnabledProviders)
		}
		known := make(map[string]bool, len(artwork.DefaultProviders))
		for _, provider := range artwork.DefaultProviders {
			known[provider] = true
		}
		for _, provider := range config.EnabledProviders {
			if !known[provider] {
				return Config{}, fmt.Errorf("unknown provider %q", provider)
			}
		}
		if raw.ImageCacheMiB != 0 {
			if raw.ImageCacheMiB < 16 || raw.ImageCacheMiB > 2048 {
				return Config{}, fmt.Errorf("image cache must be between 16 and 2048 MiB")
			}
			config.ImageCacheBytes = int64(raw.ImageCacheMiB) << 20
		}
		if raw.MaxImageMiB != 0 {
			if raw.MaxImageMiB < 1 || raw.MaxImageMiB > 100 {
				return Config{}, fmt.Errorf("maximum image size must be between 1 and 100 MiB")
			}
			config.MaxImageBytes = int64(raw.MaxImageMiB) << 20
		}
	}
	config.secureKeys = make(map[string]string, len(settings.DecryptedSecureJSONData))
	for key, value := range settings.DecryptedSecureJSONData {
		config.secureKeys[key] = value
	}
	encoded, _ := json.Marshal(struct {
		Providers  []string
		Cache, Max int64
	}{config.EnabledProviders, config.ImageCacheBytes, config.MaxImageBytes})
	sum := sha256.Sum256(encoded)
	config.fingerprint = hex.EncodeToString(sum[:])
	return config, nil
}
func uniqueSorted(values []string) []string {
	seen := map[string]bool{}
	out := []string{}
	for _, value := range values {
		if value != "" && !seen[value] {
			seen[value] = true
			out = append(out, value)
		}
	}
	sort.Strings(out)
	return out
}
