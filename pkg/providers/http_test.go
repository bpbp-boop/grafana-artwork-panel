package providers

import (
	"context"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"golang.org/x/time/rate"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (function roundTripFunc) RoundTrip(request *http.Request) (*http.Response, error) {
	return function(request)
}

func TestAPIClientGovernsEveryUpstreamRequest(t *testing.T) {
	base, err := url.Parse("https://collectionapi.metmuseum.org")
	if err != nil {
		t.Fatal(err)
	}
	var calls atomic.Int32
	client := &APIClient{
		Base:       base,
		ProviderID: "met",
		limiter:    rate.NewLimiter(rate.Every(time.Hour), 1),
		HTTP: &http.Client{Transport: roundTripFunc(func(*http.Request) (*http.Response, error) {
			calls.Add(1)
			return &http.Response{StatusCode: http.StatusOK, Header: http.Header{"Content-Type": []string{"application/json"}}, Body: io.NopCloser(strings.NewReader(`{"ok":true}`))}, nil
		})},
	}
	var target map[string]bool
	if err := client.GetJSON(context.Background(), "/first", nil, &target); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	if err := client.GetJSON(ctx, "/second", nil, &target); err == nil {
		t.Fatal("second upstream request bypassed the per-provider rate limiter")
	}
	if calls.Load() != 1 {
		t.Fatalf("transport received %d calls; want one", calls.Load())
	}
}

func TestAPIClientRejectsInvalidRateLimit(t *testing.T) {
	if _, err := NewAPIClientWithLimit("test", "https://example.com", 0, 1, "example.com"); err == nil {
		t.Fatal("zero request rate was accepted")
	}
	if _, err := NewAPIClientWithLimit("test", "https://example.com", 1, 0, "example.com"); err == nil {
		t.Fatal("zero burst was accepted")
	}
}

func TestCanceledInvocationDoesNotStrandHalfOpenCircuit(t *testing.T) {
	now := time.Now()
	breaker := newCircuit(1, time.Minute)
	breaker.now = func() time.Time { return now }
	breaker.failure()
	now = now.Add(2 * time.Minute)
	limiter := rate.NewLimiter(rate.Every(time.Hour), 1)
	limiter.Allow()
	managedProvider := &managed{id: "test", limiter: limiter, circuit: breaker}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := managedProvider.invoke(ctx, "search", func() error { return nil }); err == nil {
		t.Fatal("canceled invocation succeeded")
	}
	if !breaker.allow() {
		t.Fatal("canceled half-open trial stranded the circuit")
	}
	breaker.cancel()
	if managedProvider.failures.Load() != 0 {
		t.Fatal("caller cancellation was counted as a provider failure")
	}
}
