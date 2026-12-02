package providers

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/boden/grafana-artwork-panel/pkg/netguard"
	"github.com/boden/grafana-artwork-panel/pkg/observability"
	"golang.org/x/time/rate"
)

const maxMetadataBytes = 8 << 20

type JSONClient interface {
	GetJSON(context.Context, string, url.Values, any) error
}

type APIClient struct {
	Base       *url.URL
	HTTP       *http.Client
	ProviderID string
	limiter    *rate.Limiter
}

func NewAPIClient(providerID, base string, allowedHosts ...string) (*APIClient, error) {
	return NewAPIClientWithLimit(providerID, base, rate.Limit(4), 2, allowedHosts...)
}

func NewAPIClientWithLimit(providerID, base string, requestsPerSecond rate.Limit, burst int, allowedHosts ...string) (*APIClient, error) {
	if requestsPerSecond <= 0 || burst < 1 {
		return nil, fmt.Errorf("provider rate limit must be positive")
	}
	parsed, err := url.Parse(base)
	if err != nil {
		return nil, err
	}
	guard, httpClient, err := netguard.New(netguard.Options{AllowedHosts: allowedHosts, TotalTimeout: 15 * time.Second})
	if err != nil {
		return nil, err
	}
	if err := guard.ValidateURL(parsed); err != nil {
		return nil, err
	}
	return &APIClient{Base: parsed, HTTP: httpClient, ProviderID: providerID, limiter: rate.NewLimiter(requestsPerSecond, burst)}, nil
}

func (c *APIClient) GetJSON(ctx context.Context, path string, query url.Values, target any) error {
	started := time.Now()
	status := "success"
	defer func() { observability.ObserveProviderRequest(c.ProviderID, "http", status, time.Since(started)) }()
	if c.limiter != nil {
		waitStarted := time.Now()
		if err := c.limiter.Wait(ctx); err != nil {
			status = "rate_limited"
			observability.ObserveRateLimitWait(c.ProviderID, "http", time.Since(waitStarted))
			return fmt.Errorf("wait for provider rate limit: %w", err)
		}
		observability.ObserveRateLimitWait(c.ProviderID, "http", time.Since(waitStarted))
	}
	endpoint := c.Base.ResolveReference(&url.URL{Path: path})
	endpoint.RawQuery = query.Encode()
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint.String(), nil)
	if err != nil {
		status = "invalid_request"
		return err
	}
	request.Header.Set("Accept", "application/json")
	request.Header.Set("User-Agent", "GrafanaArtworkPanel/0.2 (+https://github.com/bpbp-boop/grafana-artwork-panel)")
	request.Header.Set("AIC-User-Agent", "grafana-artwork-panel (https://github.com/bpbp-boop/grafana-artwork-panel)")
	response, err := c.HTTP.Do(request)
	if err != nil {
		status = "transport_error"
		return fmt.Errorf("provider request failed: %w", err)
	}
	defer response.Body.Close()
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		status = "http_error"
		if response.StatusCode == http.StatusTooManyRequests {
			status = "rate_limited"
		}
		return fmt.Errorf("provider returned HTTP %d", response.StatusCode)
	}
	raw, err := io.ReadAll(io.LimitReader(response.Body, maxMetadataBytes+1))
	if err != nil {
		status = "invalid_response"
		return fmt.Errorf("read provider response: %w", err)
	}
	if len(raw) > maxMetadataBytes {
		status = "invalid_response"
		return fmt.Errorf("provider response exceeds metadata limit")
	}
	if err := json.Unmarshal(raw, target); err != nil {
		status = "invalid_response"
		return fmt.Errorf("decode provider response: %w", err)
	}
	return nil
}

func PageSize(filterLimit int) int {
	if filterLimit <= 0 {
		return 50
	}
	if filterLimit < 50 {
		return filterLimit
	}
	return 50
}
func OffsetCursor(cursor Cursor) int {
	if cursor.Offset < 0 {
		return 0
	}
	return cursor.Offset
}
func PageCursor(cursor Cursor) int {
	if cursor.Page < 1 {
		return 1
	}
	return cursor.Page
}
func Int(value int) string              { return strconv.Itoa(value) }
func SplitTerms(values []string) string { return strings.Join(values, " ") }
