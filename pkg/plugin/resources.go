package plugin

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/boden/grafana-artwork-panel/pkg/artwork"
	"github.com/boden/grafana-artwork-panel/pkg/providers"
	"github.com/grafana/grafana-plugin-sdk-go/backend"
)

const maxRequestBody = 1 << 20

type apiError struct {
	Error struct {
		Code    string `json:"code"`
		Message string `json:"message"`
	} `json:"error"`
}
type previewRequest struct {
	Filter artwork.Filter `json:"filter"`
	Limit  int            `json:"limit,omitempty"`
}
type catalogRequest struct {
	Filter artwork.Filter `json:"filter"`
}

func (a *App) CallResource(ctx context.Context, request *backend.CallResourceRequest, sender backend.CallResourceResponseSender) error {
	config, err := ParseConfig(request.PluginContext.AppInstanceSettings)
	if err != nil {
		return sendError(sender, http.StatusBadRequest, "invalid_configuration", err.Error())
	}
	path := strings.Trim(strings.TrimPrefix(strings.TrimPrefix(request.Path, "/"), "resources/"), "/")
	segments := splitPath(path)
	switch {
	case request.Method == http.MethodGet && path == "health":
		return a.resourceHealth(sender, config)
	case request.Method == http.MethodGet && path == "capabilities":
		return a.resourceCapabilities(sender, config)
	case request.Method == http.MethodPost && path == "catalogs/preview":
		var payload previewRequest
		if err := decodeBody(request.Body, &payload); err != nil {
			return sendError(sender, http.StatusBadRequest, "invalid_request", err.Error())
		}
		if err := validateProviders(&payload.Filter, config); err != nil {
			return sendError(sender, http.StatusBadRequest, "invalid_filter", err.Error())
		}
		preview, err := a.catalog.Preview(ctx, payload.Filter, payload.Limit)
		if err != nil {
			return sendError(sender, statusFor(err), "catalog_failed", err.Error())
		}
		return sendJSON(sender, http.StatusOK, preview)
	case request.Method == http.MethodPost && path == "catalogs":
		var payload catalogRequest
		if err := decodeBody(request.Body, &payload); err != nil {
			return sendError(sender, http.StatusBadRequest, "invalid_request", err.Error())
		}
		if err := validateProviders(&payload.Filter, config); err != nil {
			return sendError(sender, http.StatusBadRequest, "invalid_filter", err.Error())
		}
		snapshot, err := a.catalog.Create(ctx, payload.Filter)
		if err != nil {
			return sendError(sender, statusFor(err), "catalog_failed", err.Error())
		}
		return sendJSON(sender, http.StatusCreated, catalogResponse(snapshot))
	case request.Method == http.MethodGet && len(segments) == 5 && segments[0] == "catalogs" && segments[2] == "artworks":
		snapshotID, provider, id := segments[1], segments[3], segments[4]
		if !providerEnabled(provider, config) {
			return sendError(sender, http.StatusNotFound, "not_found", "provider is not enabled")
		}
		item, err := a.catalog.SnapshotArtwork(snapshotID, provider, id)
		if err != nil {
			return sendError(sender, http.StatusNotFound, "not_found", err.Error())
		}
		return sendJSON(sender, http.StatusOK, map[string]any{"artwork": item})
	case request.Method == http.MethodGet && len(segments) == 3 && segments[0] == "images":
		provider, id := segments[1], segments[2]
		if !providerEnabled(provider, config) {
			return sendError(sender, http.StatusNotFound, "not_found", "provider is not enabled")
		}
		size, err := parseImageSize(request.URL)
		if err != nil {
			return sendError(sender, http.StatusBadRequest, "invalid_image_size", err.Error())
		}
		proxy, err := a.imageProxy(config)
		if err != nil {
			return sendError(sender, http.StatusInternalServerError, "proxy_unavailable", "image service is unavailable")
		}
		image, err := proxy.Fetch(ctx, provider, id, size)
		if err != nil {
			return sendError(sender, http.StatusBadGateway, "image_failed", err.Error())
		}
		if header(request.Headers, "If-None-Match") == image.ETag {
			return sender.Send(&backend.CallResourceResponse{Status: http.StatusNotModified, Headers: map[string][]string{"ETag": {image.ETag}, "Cache-Control": {image.CacheControl}}})
		}
		return sender.Send(&backend.CallResourceResponse{Status: http.StatusOK, Headers: map[string][]string{"Content-Type": {image.ContentType}, "Content-Length": {strconv.Itoa(len(image.Body))}, "Cache-Control": {image.CacheControl}, "ETag": {image.ETag}, "X-Content-Type-Options": {"nosniff"}}, Body: image.Body})
	default:
		return sendError(sender, http.StatusNotFound, "not_found", "resource endpoint was not found")
	}
}
func (a *App) resourceHealth(sender backend.CallResourceResponseSender, config Config) error {
	type providerHealth struct {
		Provider string `json:"provider"`
		Status   string `json:"status"`
		Message  string `json:"message,omitempty"`
	}
	health := a.registry.AllHealth()
	providerStatuses := make([]providerHealth, 0, len(health))
	status := "ok"
	for _, source := range health {
		providerStatus := "healthy"
		if source.State == "half-open" {
			providerStatus = "degraded"
			status = "degraded"
		} else if source.State == "open" {
			providerStatus = "unavailable"
			status = "degraded"
		}
		providerStatuses = append(providerStatuses, providerHealth{Provider: source.ID, Status: providerStatus, Message: source.LastError})
	}
	payload := map[string]any{"status": status, "version": Version, "providers": providerStatuses}
	if proxy, err := a.imageProxy(config); err == nil {
		payload["imageProxy"] = proxy.Metrics()
	}
	return sendJSON(sender, http.StatusOK, payload)
}
func (a *App) resourceCapabilities(sender backend.CallResourceResponseSender, config Config) error {
	type providerInfo struct {
		ID          string           `json:"id"`
		Name        string           `json:"name"`
		Enabled     bool             `json:"enabled"`
		Supports    map[string]bool  `json:"supports"`
		Limitations []string         `json:"limitations,omitempty"`
		Health      providers.Health `json:"health"`
	}
	items := []providerInfo{}
	for _, id := range a.registry.IDs() {
		adapter, _ := a.registry.Provider(id)
		capabilities := adapter.Capabilities()
		supports := make(map[string]bool, len(capabilities.ServerFilters)+len(capabilities.ReliableFields))
		for _, field := range capabilities.ServerFilters {
			supports[field] = true
		}
		for _, field := range capabilities.ReliableFields {
			supports[field] = true
		}
		items = append(items, providerInfo{ID: id, Name: adapter.DisplayName(), Enabled: providerEnabled(id, config), Supports: supports, Limitations: capabilities.Limitations, Health: a.registry.Health(id)})
	}
	payload := map[string]any{"providers": items, "taxonomyVersion": "1", "workTypes": []string{"painting", "drawing", "print", "photograph", "sculpture", "textile", "other"}, "defaults": map[string]any{"providers": config.EnabledProviders, "publicDomainOnly": true, "catalogLimit": artwork.DefaultCatalogLimit, "minDisplaySeconds": 10}}
	return sendJSON(sender, http.StatusOK, payload)
}
func validateProviders(filter *artwork.Filter, config Config) error {
	if len(filter.Providers) == 0 {
		filter.Providers = append([]string(nil), config.EnabledProviders...)
		return nil
	}
	for _, provider := range filter.Providers {
		if !providerEnabled(provider, config) {
			return fmt.Errorf("provider %q is not enabled", provider)
		}
	}
	return nil
}
func providerEnabled(id string, config Config) bool {
	for _, enabled := range config.EnabledProviders {
		if id == enabled {
			return true
		}
	}
	return false
}
func splitPath(path string) []string {
	if path == "" {
		return nil
	}
	raw := strings.Split(path, "/")
	out := make([]string, 0, len(raw))
	for _, part := range raw {
		decoded, err := url.PathUnescape(part)
		if err != nil || decoded == "" || strings.ContainsAny(decoded, "/\\") {
			return nil
		}
		out = append(out, decoded)
	}
	return out
}
func parseImageSize(rawURL string) (providers.ImageSize, error) {
	parsed, err := url.Parse(rawURL)
	if err != nil {
		return providers.ImageSize{}, fmt.Errorf("invalid request URL")
	}
	query := parsed.Query()
	width, err := parseDimension(query.Get("width"))
	if err != nil {
		return providers.ImageSize{}, fmt.Errorf("invalid width")
	}
	height, err := parseDimension(query.Get("height"))
	if err != nil {
		return providers.ImageSize{}, fmt.Errorf("invalid height")
	}
	fit := query.Get("fit")
	if fit == "" {
		fit = "contain"
	}
	if fit != "contain" && fit != "cover" && fit != "natural" {
		return providers.ImageSize{}, fmt.Errorf("invalid fit")
	}
	return providers.ImageSize{Width: width, Height: height, Fit: fit}, nil
}
func parseDimension(value string) (int, error) {
	if value == "" {
		return 0, nil
	}
	number, err := strconv.Atoi(value)
	if err != nil || number < 1 || number > 4096 {
		return 0, fmt.Errorf("dimension out of range")
	}
	return number, nil
}
func decodeBody(raw []byte, target any) error {
	if len(raw) == 0 {
		return fmt.Errorf("request body is required")
	}
	if len(raw) > maxRequestBody {
		return fmt.Errorf("request body exceeds size limit")
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(target); err != nil {
		return fmt.Errorf("invalid JSON request")
	}
	if err := decoder.Decode(&struct{}{}); err != io.EOF {
		return fmt.Errorf("request body must contain one JSON object")
	}
	return nil
}
func catalogResponse(snapshot *artwork.Snapshot) map[string]any {
	resp := map[string]any{
		"snapshot":       snapshot.ID,
		"revision":       snapshot.Revision,
		"fingerprint":    snapshot.Fingerprint,
		"generatedAt":    snapshot.CreatedAt.Format(time.RFC3339Nano),
		"expiresAt":      snapshot.ExpiresAt.Format(time.RFC3339Nano),
		"count":          snapshot.Total(),
		"providerCounts": snapshot.CountsByProvider,
		"keys":           snapshot.CandidateKeys,
		"warnings":       snapshot.Warnings,
		"truncated":      snapshot.Truncated,
	}
	if artists := snapshot.ArtistsByKey(); len(artists) > 0 {
		resp["artists"] = artists
	}
	return resp
}
func sendJSON(sender backend.CallResourceResponseSender, status int, payload any) error {
	raw, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	return sender.Send(&backend.CallResourceResponse{Status: status, Headers: map[string][]string{"Content-Type": {"application/json; charset=utf-8"}, "Cache-Control": {"no-store"}, "X-Content-Type-Options": {"nosniff"}}, Body: raw})
}
func sendError(sender backend.CallResourceResponseSender, status int, code, message string) error {
	payload := apiError{}
	payload.Error.Code = code
	payload.Error.Message = message
	return sendJSON(sender, status, payload)
}
func statusFor(err error) int {
	if err == nil {
		return http.StatusOK
	}
	text := strings.ToLower(err.Error())
	if strings.Contains(text, "unknown provider") || strings.Contains(text, "must be") || strings.Contains(text, "cannot") || strings.Contains(text, "invalid") {
		return http.StatusBadRequest
	}
	return http.StatusServiceUnavailable
}
func header(headers map[string][]string, name string) string {
	for key, values := range headers {
		if strings.EqualFold(key, name) && len(values) > 0 {
			return values[0]
		}
	}
	return ""
}
