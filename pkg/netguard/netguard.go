// Package netguard builds HTTP clients restricted to explicitly trusted public hosts.
package netguard

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"
)

type Options struct {
	AllowedHosts    []string
	AllowHTTP       bool
	AllowPrivateIPs bool
	TotalTimeout    time.Duration
}

type Guard struct {
	allowed      map[string]struct{}
	allowHTTP    bool
	allowPrivate bool
}

func New(options Options) (*Guard, *http.Client, error) {
	guard := &Guard{allowed: map[string]struct{}{}, allowHTTP: options.AllowHTTP, allowPrivate: options.AllowPrivateIPs}
	for _, host := range options.AllowedHosts {
		host = canonicalHost(host)
		if host == "" || strings.Contains(host, ":") {
			return nil, nil, fmt.Errorf("invalid allowed host %q", host)
		}
		guard.allowed[host] = struct{}{}
	}
	if len(guard.allowed) == 0 {
		return nil, nil, fmt.Errorf("at least one allowed host is required")
	}
	dialer := &net.Dialer{Timeout: 5 * time.Second, KeepAlive: 30 * time.Second}
	transport := &http.Transport{Proxy: nil, ForceAttemptHTTP2: true, MaxIdleConns: 32, MaxIdleConnsPerHost: 8, IdleConnTimeout: 90 * time.Second, TLSHandshakeTimeout: 5 * time.Second, ResponseHeaderTimeout: 8 * time.Second, ExpectContinueTimeout: time.Second}
	transport.DialContext = func(ctx context.Context, network, address string) (net.Conn, error) {
		host, port, err := net.SplitHostPort(address)
		if err != nil {
			return nil, err
		}
		if !guard.HostAllowed(host) {
			return nil, fmt.Errorf("outbound host is not allowed")
		}
		addresses, err := net.DefaultResolver.LookupIPAddr(ctx, host)
		if err != nil {
			return nil, fmt.Errorf("resolve upstream host: %w", err)
		}
		var last error
		for _, resolved := range addresses {
			if !guard.allowPrivate && !publicIP(resolved.IP) {
				last = fmt.Errorf("upstream resolved to a non-public address")
				continue
			}
			connection, connectErr := dialer.DialContext(ctx, network, net.JoinHostPort(resolved.IP.String(), port))
			if connectErr == nil {
				return connection, nil
			}
			last = connectErr
		}
		if last == nil {
			last = fmt.Errorf("upstream host resolved to no addresses")
		}
		return nil, last
	}
	if options.TotalTimeout <= 0 {
		options.TotalTimeout = 20 * time.Second
	}
	client := &http.Client{Transport: transport, Timeout: options.TotalTimeout, CheckRedirect: func(request *http.Request, via []*http.Request) error {
		if len(via) >= 5 {
			return fmt.Errorf("too many redirects")
		}
		return guard.ValidateURL(request.URL)
	}}
	return guard, client, nil
}

func (g *Guard) HostAllowed(host string) bool { _, ok := g.allowed[canonicalHost(host)]; return ok }
func (g *Guard) ValidateURL(target *url.URL) error {
	if target == nil {
		return fmt.Errorf("missing upstream URL")
	}
	if target.User != nil {
		return fmt.Errorf("upstream URL userinfo is forbidden")
	}
	if target.Scheme != "https" && !(g.allowHTTP && target.Scheme == "http") {
		return fmt.Errorf("upstream URL scheme is forbidden")
	}
	if target.Port() != "" && target.Port() != "443" && !(g.allowHTTP && target.Port() != "") {
		return fmt.Errorf("upstream URL port is forbidden")
	}
	host := target.Hostname()
	if !g.HostAllowed(host) {
		return fmt.Errorf("upstream URL host is not allowed")
	}
	if ip := net.ParseIP(host); ip != nil && !g.allowPrivate {
		return fmt.Errorf("literal IP upstream URLs are forbidden")
	}
	return nil
}
func canonicalHost(host string) string {
	return strings.TrimSuffix(strings.ToLower(strings.TrimSpace(host)), ".")
}
func publicIP(ip net.IP) bool {
	return ip != nil && ip.IsGlobalUnicast() && !ip.IsPrivate() && !ip.IsLoopback() && !ip.IsLinkLocalMulticast() && !ip.IsLinkLocalUnicast() && !ip.IsUnspecified()
}
