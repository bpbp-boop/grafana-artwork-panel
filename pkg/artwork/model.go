// Package artwork defines the provider-neutral model and catalog behavior.
package artwork

import (
	"fmt"
	"strings"
)

type NamespacedTag struct {
	Namespace string `json:"namespace"`
	Value     string `json:"value"`
}

type RightsStatement struct {
	Label string `json:"label"`
	URL   string `json:"url,omitempty"`
}

type ImageKind string

const (
	ImageDirect ImageKind = "direct"
	ImageIIIF   ImageKind = "iiif"
)

type ImageDescriptor struct {
	Kind            ImageKind `json:"kind"`
	ProviderAssetID string    `json:"providerAssetId"`
	Width           int       `json:"width,omitempty"`
	Height          int       `json:"height,omitempty"`
	AltText         string    `json:"altText,omitempty"`
	upstreamURL     string
}

func (i *ImageDescriptor) SetUpstreamURL(raw string) { i.upstreamURL = raw }
func (i ImageDescriptor) UpstreamURL() string        { return i.upstreamURL }

type Artwork struct {
	Key             string           `json:"key"`
	Provider        string           `json:"provider"`
	ProviderID      string           `json:"providerId"`
	Title           string           `json:"title"`
	Artist          string           `json:"artist,omitempty"`
	ArtistCountries []string         `json:"artistCountries"`
	ArtistRegions   []string         `json:"artistRegions"`
	DateDisplay     string           `json:"dateDisplay,omitempty"`
	YearEarliest    *int             `json:"yearEarliest,omitempty"`
	YearLatest      *int             `json:"yearLatest,omitempty"`
	WorkTypes       []string         `json:"workTypes"`
	Media           []string         `json:"media"`
	Subjects        []string         `json:"subjects"`
	RawTags         []NamespacedTag  `json:"rawTags"`
	Places          []string         `json:"places"`
	Styles          []string         `json:"styles"`
	PublicDomain    *bool            `json:"publicDomain"`
	Rights          *RightsStatement `json:"rights,omitempty"`
	SourceURL       string           `json:"sourceUrl"`
	Attribution     string           `json:"attribution"`
	Image           ImageDescriptor  `json:"image"`
}

func NewKey(provider, id string) string { return provider + ":" + id }

func (a Artwork) Validate() error {
	if strings.TrimSpace(a.Provider) == "" || strings.TrimSpace(a.ProviderID) == "" {
		return fmt.Errorf("provider and provider ID are required")
	}
	if a.Key != NewKey(a.Provider, a.ProviderID) {
		return fmt.Errorf("invalid artwork key")
	}
	if strings.TrimSpace(a.Title) == "" || strings.TrimSpace(a.SourceURL) == "" || strings.TrimSpace(a.Attribution) == "" {
		return fmt.Errorf("title, source URL, and attribution are required")
	}
	if a.Image.Kind != ImageDirect && a.Image.Kind != ImageIIIF {
		return fmt.Errorf("unsupported image kind %q", a.Image.Kind)
	}
	if strings.TrimSpace(a.Image.ProviderAssetID) == "" {
		return fmt.Errorf("provider asset ID is required")
	}
	return nil
}

func Bool(value bool) *bool { return &value }
func Year(value int) *int   { return &value }
