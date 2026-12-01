# Changelog

## Unreleased

- Added the `boden-artwork-app` app plugin and `boden-artwork-panel` nested visualization.
- Added normalized provider filters, preview/count states, provider health, weighting, and accessible metadata display.
- Added same-origin resource client, atomic image/metadata loading, image preload/decode, and resilient absolute-deadline rotation.
- Added per-user shuffle persistence with browser-local fallback, option migration, unit tests, and Grafana Playwright coverage.
- Added five governed museum adapters, pinned catalog snapshots, bounded caches, circuit breakers, Prometheus metrics, and an allowlisted image proxy with catalog-admission and content validation.
- Added reproducible validated unsigned Linux amd64 and Windows amd64 archives using Grafana's platform-suffixed backend executable convention.
- Added an opt-in, rate-limited five-provider live smoke command that validates search, detail normalization, and allowlisted image-proxy delivery without joining the offline test suite.
- Updated Cleveland, SMK, Art Institute of Chicago, Met, and V&A adapter handling for current upstream schemas and delivery behavior found by the live smoke.
