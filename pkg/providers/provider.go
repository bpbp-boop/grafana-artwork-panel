// Package providers defines the adapter contract and resilient provider runtime.
package providers

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"sort"
	"sync"
	"sync/atomic"
	"time"

	"github.com/boden/grafana-artwork-panel/pkg/artwork"
	"github.com/boden/grafana-artwork-panel/pkg/observability"
	"golang.org/x/time/rate"
)

type Capabilities struct {
	ServerFilters  []string `json:"serverFilters"`
	ReliableFields []string `json:"reliableFields"`
	Limitations    []string `json:"limitations,omitempty"`
}

type Cursor struct {
	Token  string `json:"token,omitempty"`
	Offset int    `json:"offset,omitempty"`
	Page   int    `json:"page,omitempty"`
}

type Page struct {
	Artworks       []artwork.Artwork `json:"artworks"`
	Next           *Cursor           `json:"next,omitempty"`
	EstimatedTotal int               `json:"estimatedTotal,omitempty"`
}

type ImageSize struct {
	Width, Height int
	Fit           string
}

type ImageRequest struct {
	URL          *url.URL
	Headers      http.Header
	AllowedHosts []string
}

type Provider interface {
	ID() string
	DisplayName() string
	Capabilities() Capabilities
	Search(context.Context, artwork.Filter, Cursor) (Page, error)
	Get(context.Context, string) (artwork.Artwork, error)
	ResolveImage(context.Context, artwork.Artwork, ImageSize) (ImageRequest, error)
}

var ErrCircuitOpen = errors.New("provider circuit is open")

type Health struct {
	ID        string `json:"id"`
	State     string `json:"state"`
	Failures  uint64 `json:"failures"`
	Requests  uint64 `json:"requests"`
	LastError string `json:"lastError,omitempty"`
}

type circuit struct {
	mu        sync.Mutex
	failures  int
	threshold int
	openedAt  time.Time
	cooldown  time.Duration
	trial     bool
	now       func() time.Time
}

func newCircuit(threshold int, cooldown time.Duration) *circuit {
	return &circuit{threshold: threshold, cooldown: cooldown, now: time.Now}
}
func (c *circuit) allow() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.openedAt.IsZero() {
		return true
	}
	if c.now().Sub(c.openedAt) < c.cooldown {
		return false
	}
	if c.trial {
		return false
	}
	c.trial = true
	return true
}
func (c *circuit) success() {
	c.mu.Lock()
	c.failures = 0
	c.openedAt = time.Time{}
	c.trial = false
	c.mu.Unlock()
}
func (c *circuit) failure() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.trial = false
	c.failures++
	if c.failures >= c.threshold {
		c.openedAt = c.now()
	}
}
func (c *circuit) cancel() {
	c.mu.Lock()
	c.trial = false
	c.mu.Unlock()
}
func (c *circuit) state() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.openedAt.IsZero() {
		return "closed"
	}
	if c.now().Sub(c.openedAt) >= c.cooldown {
		return "half-open"
	}
	return "open"
}

type managed struct {
	id        string
	provider  Provider
	limiter   *rate.Limiter
	circuit   *circuit
	requests  atomic.Uint64
	failures  atomic.Uint64
	mu        sync.Mutex
	lastError string
}

func (m *managed) invoke(ctx context.Context, operation string, call func() error) error {
	started := time.Now()
	if !m.circuit.allow() {
		observability.ObserveProviderRequest(m.id, operation, "circuit_open", time.Since(started))
		observability.SetCircuitState(m.id, m.circuit.state())
		return ErrCircuitOpen
	}
	observability.SetCircuitState(m.id, m.circuit.state())
	waitStarted := time.Now()
	if err := m.limiter.Wait(ctx); err != nil {
		observability.ObserveRateLimitWait(m.id, "operation", time.Since(waitStarted))
		observability.ObserveProviderRequest(m.id, operation, "rate_limited", time.Since(started))
		m.circuit.cancel()
		return err
	}
	observability.ObserveRateLimitWait(m.id, "operation", time.Since(waitStarted))
	m.requests.Add(1)
	if err := call(); err != nil {
		if ctx.Err() != nil {
			m.circuit.cancel()
			observability.ObserveProviderRequest(m.id, operation, "canceled", time.Since(started))
			return ctx.Err()
		}
		m.failures.Add(1)
		m.circuit.failure()
		observability.ObserveProviderRequest(m.id, operation, "error", time.Since(started))
		observability.SetCircuitState(m.id, m.circuit.state())
		m.mu.Lock()
		m.lastError = sanitizeError(err)
		m.mu.Unlock()
		return err
	}
	m.circuit.success()
	observability.ObserveProviderRequest(m.id, operation, "success", time.Since(started))
	observability.SetCircuitState(m.id, m.circuit.state())
	m.mu.Lock()
	m.lastError = ""
	m.mu.Unlock()
	return nil
}
func sanitizeError(err error) string {
	if err == nil {
		return ""
	}
	text := err.Error()
	if len(text) > 160 {
		text = text[:160]
	}
	return text
}

type Registry struct{ providers map[string]*managed }

func NewRegistry(adapters ...Provider) (*Registry, error) {
	r := &Registry{providers: make(map[string]*managed, len(adapters))}
	for _, adapter := range adapters {
		id := adapter.ID()
		if id == "" {
			return nil, fmt.Errorf("provider has empty ID")
		}
		if _, exists := r.providers[id]; exists {
			return nil, fmt.Errorf("duplicate provider %q", id)
		}
		r.providers[id] = &managed{id: id, provider: adapter, limiter: rate.NewLimiter(rate.Limit(2), 2), circuit: newCircuit(5, time.Minute)}
	}
	observability.Initialize(r.IDs())
	return r, nil
}
func (r *Registry) IDs() []string {
	ids := make([]string, 0, len(r.providers))
	for id := range r.providers {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	return ids
}
func (r *Registry) Provider(id string) (Provider, bool) {
	managed, ok := r.providers[id]
	if !ok {
		return nil, false
	}
	return managed.provider, true
}
func (r *Registry) Search(ctx context.Context, id string, filter artwork.Filter, cursor Cursor) (page Page, err error) {
	m, ok := r.providers[id]
	if !ok {
		return page, fmt.Errorf("unknown provider %q", id)
	}
	err = m.invoke(ctx, "search", func() error {
		var callErr error
		page, callErr = m.provider.Search(ctx, filter, cursor)
		return callErr
	})
	return
}
func (r *Registry) Get(ctx context.Context, id, providerID string) (result artwork.Artwork, err error) {
	m, ok := r.providers[id]
	if !ok {
		return result, fmt.Errorf("unknown provider %q", id)
	}
	err = m.invoke(ctx, "get", func() error { var callErr error; result, callErr = m.provider.Get(ctx, providerID); return callErr })
	return
}
func (r *Registry) ResolveImage(ctx context.Context, id string, item artwork.Artwork, size ImageSize) (result ImageRequest, err error) {
	m, ok := r.providers[id]
	if !ok {
		return result, fmt.Errorf("unknown provider %q", id)
	}
	err = m.invoke(ctx, "resolve_image", func() error {
		var callErr error
		result, callErr = m.provider.ResolveImage(ctx, item, size)
		return callErr
	})
	return
}
func (r *Registry) Health(id string) Health {
	m, ok := r.providers[id]
	if !ok {
		return Health{ID: id, State: "unknown"}
	}
	m.mu.Lock()
	last := m.lastError
	m.mu.Unlock()
	state := m.circuit.state()
	observability.SetCircuitState(id, state)
	return Health{ID: id, State: state, Failures: m.failures.Load(), Requests: m.requests.Load(), LastError: last}
}
func (r *Registry) AllHealth() []Health {
	ids := r.IDs()
	out := make([]Health, 0, len(ids))
	for _, id := range ids {
		out = append(out, r.Health(id))
	}
	return out
}
