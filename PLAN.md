# Grafana Artwork Plugin Implementation Plan

## 1. Objective

Build an installable Grafana app plugin that bundles an **Artwork** panel and a small backend service. The panel displays rotating artwork from multiple open museum collections without requiring users to create or configure Grafana datasources.

The plugin must provide:

- Independent artwork timing that is unaffected by dashboard refreshes.
- A genuinely shuffled rotation with no displayed duplicates until the current eligible catalog has been exhausted.
- Normalized filtering across providers for subjects, dates, work types, artist origins, rights, and image properties.
- CORS-safe and CORP-safe image delivery through the Grafana plugin backend.
- Several useful no-key providers by default, plus an adapter model for adding more providers.
- Atomic artwork metadata so the image, title, artist, date, source, and link always remain synchronized.

## 2. Product and Packaging Decision

Implement this as an **app plugin with a backend and a nested panel**, not as a browser-only panel plugin.

```text
Artwork panel (React)
        |
        | same-origin Grafana resource requests
        v
Artwork app backend (Go)
        |
        | provider-specific, rate-limited requests
        v
Museum metadata APIs and image/IIIF services
```

Reasons:

- A panel-only implementation would reproduce the CORS and CORP failures encountered in the prototype dashboard.
- A backend can normalize incompatible APIs, safely proxy images, enforce timeouts and size limits, and cache responses.
- An app plugin can bundle the backend and panel so users do not need a datasource.
- Optional provider API keys can later be stored in Grafana `secureJsonData` at app level.

Use a publisher-scoped plugin identifier:

- App ID: `<publisher>-artwork-app`
- Nested panel ID: `<publisher>-artwork-panel`
- Display name: `Artwork`

Do not use `grafana-artwork-panel` as the final ID unless Grafana Labs is the publisher. Target Grafana `>=12.3.0` initially, including the current Grafana 12.3 installation, and test against current Grafana 12 and 13 releases.

## 3. User Experience

After an administrator installs and enables the app, a dashboard editor should be able to:

1. Add the **Artwork** visualization.
2. Select providers or accept the defaults.
3. Choose subject presets and advanced include/exclude tags.
4. Select a year range and other artwork constraints.
5. Set a display duration and transition.
6. Preview matching works and the eligible catalog count.
7. Save the dashboard.

No query editor and no datasource selection should be shown.

### Panel display options

- Display duration with seconds, minutes, and hours.
- Transition: none or crossfade.
- Fit: contain, cover, or natural.
- Optional blurred/background fill for letterboxed images.
- Pause on hover.
- Show/hide title, artist, date, museum, and attribution.
- Metadata placement and contrast/background controls.
- Click artwork to open its canonical museum page.
- Optional tooltip and accessible alternative text.
- Optional provider weighting:
  - Equal chance per artwork.
  - Equal chance per provider.
  - Custom provider weights.

### Filtering options

- Providers: multi-select.
- Work types: painting, drawing, print, photograph, sculpture, textile, and other types supported by providers.
- Year minimum and maximum, including BCE values.
- Date matching mode:
  - Artwork date overlaps selected range.
  - Artwork date is wholly contained in selected range.
- Handling of unknown dates: include or exclude.
- Canonical subject presets:
  - Landscape
  - Maritime
  - Ships
  - Harbours and ports
  - Cities and towns
  - Architecture
  - Portraits
  - Still life
  - Animals
  - Historical scenes
- Include-tag chips with `match any` or `match all`.
- Exclude-tag chips.
- Preset exclusion for religious, biblical, devotional, and mythological subjects.
- Named artist include/exclude.
- Artist country and broader region filters.
- Public-domain/open-access only, enabled by default.
- Image orientation and minimum image dimensions.
- Option to include records with incomplete metadata.

The editor must label metadata-dependent exclusions as best-effort. Sparse provider records cannot be classified perfectly without image analysis.

## 4. Normalized Data Model

All provider adapters must produce one canonical record.

```ts
interface Artwork {
  key: string;                 // provider + stable provider ID
  provider: string;
  providerId: string;
  title: string;
  artist?: string;
  artistCountries: string[];
  artistRegions: string[];
  dateDisplay?: string;
  yearEarliest?: number;
  yearLatest?: number;
  workTypes: string[];
  media: string[];
  subjects: string[];          // canonical tags
  rawTags: NamespacedTag[];    // provider-specific tags preserved for advanced use
  places: string[];
  styles: string[];
  publicDomain: boolean | null;
  rights?: RightsStatement;
  sourceUrl: string;
  attribution: string;
  image: ImageDescriptor;
}

interface ImageDescriptor {
  kind: 'direct' | 'iiif';
  providerAssetId: string;
  width?: number;
  height?: number;
  altText?: string;
}
```

The backend must never return an arbitrary upstream image URL that the browser fetches directly. The panel receives a plugin resource URL derived from the provider and stable artwork ID.

## 5. Provider Adapter Contract

Define a Go interface along these lines:

```go
type Provider interface {
    ID() string
    DisplayName() string
    Capabilities() Capabilities
    Search(ctx context.Context, filter Filter, cursor Cursor) (Page, error)
    Get(ctx context.Context, id string) (Artwork, error)
    ResolveImage(ctx context.Context, artwork Artwork, size ImageSize) (ImageRequest, error)
}
```

Each adapter is responsible for:

- Translating supported canonical filters into provider-side query parameters.
- Post-filtering fields that the upstream API cannot filter.
- Pagination and stable identifiers.
- Mapping dates, subjects, artist metadata, rights, and attribution.
- Choosing safe image sizes and respecting provider-specific IIIF rules.
- Declaring missing or unreliable capabilities to the editor.
- Obeying provider rate limits and usage terms.

The core must not contain provider-specific JSON parsing or URL construction.

## 6. Canonical Tags and Filter Compilation

Create a versioned controlled vocabulary with hierarchy and synonyms. Examples:

```text
maritime
  harbour       <- harbor, harbour, port, marina, dock
  vessel        <- ship, boat, frigate, barque, steamer
  shipwreck     <- wreck, shipwreck, wrecked vessel

settlement
  city
  town
  village

landscape
  coast
  mountain
  river
  pastoral
```

Maintain mappings as reviewed data files with tests rather than scattered string regular expressions. Preserve raw provider terms as namespaced tags such as `aic:subject` and `met:tag`.

Filtering flow:

1. Canonicalize the panel filter and compute a stable SHA-256 filter fingerprint.
2. Push supported constraints down into each provider query.
3. Normalize returned records.
4. Apply remaining canonical filters locally.
5. Produce an immutable eligible catalog snapshot with a revision hash.
6. Report counts by provider and warnings about incomplete metadata coverage.

## 7. Catalog and No-Duplicate Rotation

### Guarantee

The no-duplicate guarantee applies to **successfully displayed artwork in the current eligible catalog snapshot**. The snapshot is pinned for a cycle. New upstream records enter the following cycle rather than resetting an active rotation.

### Shuffle bag

For each `(Grafana user, dashboard UID, panel ID, filter fingerprint)`:

1. Obtain the ordered candidate keys for the pinned catalog snapshot.
2. Generate a seed from a cryptographically secure random source.
3. Use an unbiased Fisher-Yates shuffle.
4. Store the shuffled queue or equivalent compact reproducible state.
5. Advance only after the next image has loaded and decoded successfully.
6. Quarantine broken records for the remainder of the cycle.
7. After exhausting the valid queue, create a new shuffle.
8. If the pool contains more than one item, prevent the new cycle's first item from matching the previous cycle's last item.

Persist rotation state through Grafana user storage, with a documented browser-local fallback only where the Grafana storage API is unavailable. Do not write rotation state into dashboard panel options because that would dirty the dashboard continuously.

Add an early technical spike to measure user-storage limits with 1,000, 5,000, and 20,000 candidate IDs. Depending on the result, persist either:

- The queue directly; or
- A seed, cursor, catalog revision, last item, and compact seen bitset.

The maximum materialized catalog size must be explicit and configurable. Start with 5,000 eligible works per panel filter and expose the actual eligible count in the editor. Provider adapters that support stable random access may later exceed this without materializing every record.

### Failure semantics

- Failed metadata or images must not cause the current artwork to disappear.
- A failed candidate is skipped and quarantined for the current cycle.
- A provider enters a temporary circuit-breaker state after repeated failures.
- The panel continues with healthy providers.
- An empty catalog shows a useful configuration/error state rather than a blank panel.

## 8. Independent Rotation Timer

The panel owns an absolute deadline, `nextChangeAt`, and must not derive rotation from Grafana dashboard refreshes.

Implementation rules:

- Use a one-shot timer scheduled against the absolute deadline.
- Keep timer state outside render-sensitive code so React rerenders do not reset it.
- Prefetch metadata and the image for the next artwork before the deadline.
- Decode the image before crossfading.
- If preloading is late, retain the current artwork until the replacement is ready.
- When returning from a hidden/background tab, advance at most once rather than rapidly replaying every missed interval.
- Persist enough timing state to avoid restarting the duration whenever the dashboard refreshes.
- Reschedule cleanly when the user changes the duration.
- Add deterministic fake-clock tests for refreshes, remounts, backgrounding, and option changes.

## 9. Backend Resource API

Initial resource endpoints:

```text
GET  /resources/health
GET  /resources/capabilities
POST /resources/catalogs/preview
POST /resources/catalogs
GET  /resources/catalogs/{snapshot}/artworks/{provider}/{id}
GET  /resources/images/{provider}/{id}?width=&height=&fit=
```

Exact paths may change during implementation, but responsibilities should remain separate:

- `capabilities`: providers, filter support, work types, and known limitations.
- `preview`: samples and estimated counts without creating rotation state.
- `catalogs`: canonical filter to pinned candidate snapshot.
- `artworks`: normalized atomic metadata.
- `images`: safe same-origin image delivery.

Use `getBackendSrv()` from the panel for all resource requests so Grafana authentication and subpath deployments work correctly.

## 10. Image Proxy and Cache

The backend image endpoint must:

- Accept only provider IDs and artwork IDs, never arbitrary URLs.
- Resolve upstream hosts through an adapter-owned allowlist.
- Revalidate every redirect target against that allowlist.
- Use strict connect, response-header, and total request timeouts.
- Limit response bytes and reject non-image content types.
- Prefer provider-recommended cached IIIF sizes.
- Read IIIF metadata when needed to avoid requests above 100% scale.
- Generate a width close to the rendered panel width and device pixel ratio, with a configurable maximum.
- Return appropriate `Content-Type`, `Cache-Control`, and `ETag` headers.
- Use bounded in-memory metadata and image caches with eviction.
- Deduplicate concurrent requests for the same upstream object.
- Never rely on plugin-local files for persistent caching.

Default cache proposal:

- Metadata cache: 30 minutes, bounded by entry count.
- Catalog snapshot cache: 6 hours, stale-while-revalidate where safe.
- Image cache: 256 MiB maximum, configurable at app level.
- Browser cache: provider-aware, normally at least 24 hours for immutable image IDs.

## 11. Provider Roadmap

### MVP providers: no API key

Implement in this order:

1. Cleveland Museum of Art
2. SMK — National Gallery of Denmark
3. Art Institute of Chicago
4. Metropolitan Museum of Art
5. Victoria and Albert Museum

The first two establish the vertical slice using APIs already exercised in the prototype. AIC validates robust IIIF sizing and proxying. Met and V&A validate substantially different metadata and pagination models.

### Follow-up providers

- Rijksmuseum
- Getty Museum
- Museums Victoria
- Wikimedia Commons/Wikidata
- Additional standards-compliant IIIF collections

### Optional-key providers

- Harvard Art Museums
- Europeana
- Smithsonian Open Access

Keys must be configured once in the app configuration page and stored in `secureJsonData`. The default plugin must remain fully functional without any keys.

## 12. Suggested Repository Layout

Use the official Grafana app-with-backend scaffold and nested-plugin conventions. A likely layout is:

```text
grafana-artwork-panel/
  README.md
  PLAN.md
  CHANGELOG.md
  package.json
  go.mod
  Magefile.go
  src/
    plugin.json
    module.ts
    app/
      AppConfig.tsx
    panel/
      plugin.json
      module.ts
      ArtworkPanel.tsx
      options.ts
      state.ts
      timer.ts
  pkg/
    plugin/
      app.go
      resources.go
    artwork/
      model.go
      filter.go
      catalog.go
      taxonomy.go
    providers/
      provider.go
      cleveland/
      smk/
      artic/
      met/
      vam/
    imageproxy/
    cache/
  data/
    taxonomy/
    provider-fixtures/
  tests/
    e2e/
```

Adjust exact generated paths to the current Grafana scaffold rather than fighting the tool's conventions.

## 13. Implementation Milestones

### Milestone 0: decisions and scaffold

Deliverables:

- Decide internal-only versus public Grafana Catalog distribution.
- Choose publisher namespace and final plugin IDs.
- Confirm supported Grafana range.
- Scaffold an app plugin with Go backend and nested panel.
- Add formatting, linting, unit tests, and Grafana end-to-end test workflow.
- Establish CI for frontend build, Go tests, plugin validation, and E2E tests.

Acceptance criteria:

- Plugin installs in a clean Grafana 12.3 development container.
- Artwork panel appears in the visualization picker.
- Panel can call a backend health resource through a Grafana subpath.

### Milestone 1: Cleveland vertical slice

Deliverables:

- Canonical artwork model.
- Provider interface.
- Cleveland adapter.
- Backend metadata and same-origin image endpoints.
- Panel with contain/cover modes and atomic metadata display.
- Independent timer with a temporary in-memory queue.

Acceptance criteria:

- A dashboard displays Cleveland artwork without a datasource.
- No browser request goes directly to the museum image host.
- Dashboard refreshes do not reset the artwork timer.
- Title, artist, image, source link, and attribution always agree.

### Milestone 2: catalog, filters, and persistent shuffle

Deliverables:

- Canonical filters and versioned taxonomy.
- Catalog snapshot and filter fingerprinting.
- Cryptographically seeded Fisher-Yates shuffle bag.
- Grafana user-storage persistence.
- Preview samples and eligible counts.
- Subject, date, work type, rights, region, orientation, and include/exclude controls.

Acceptance criteria:

- Property tests demonstrate every candidate appears exactly once per cycle.
- Reloading the dashboard continues the active cycle.
- Multiple Grafana refreshes do not alter rotation state.
- Changing a filter creates a separate state keyed by its fingerprint.
- A new cycle never starts with the previous cycle's final item when the pool has at least two works.

### Milestone 3: SMK and resilient multi-provider selection

Deliverables:

- SMK adapter.
- Provider weighting modes.
- Per-provider rate limiter and circuit breaker.
- Failure quarantine and fallback behaviour.
- Capability and metadata-coverage reporting.

Acceptance criteria:

- One panel rotates across Cleveland and SMK without duplicates in its pinned catalog.
- Loss of either provider does not blank the panel.
- Broken candidates are skipped without rapid retry loops.

### Milestone 4: AIC, Met, and V&A

Deliverables:

- AIC adapter with safe IIIF size calculation.
- Met adapter.
- V&A adapter.
- Provider contract fixtures and recorded response tests.
- Attribution and rights-display refinements.

Acceptance criteria:

- All five providers pass the same adapter contract suite.
- AIC images work without CORS, CORP, 403, or greater-than-100%-scale errors.
- Filters give consistent canonical results where provider metadata permits.

### Milestone 5: hardening and administration

Deliverables:

- Bounded caches and concurrent-request deduplication.
- App configuration page for provider enablement, cache limits, and optional keys.
- Backend metrics for request duration, failures, cache hits, candidates, and quarantined images.
- Source-health information in the panel editor.
- Accessibility review.
- Security review of image proxy, redirects, input validation, and secrets.
- Load and soak tests using wallboard-style long-running dashboards.

Acceptance criteria:

- Memory remains bounded during a 24-hour soak test.
- Provider outages recover automatically.
- Arbitrary-host and redirect-based SSRF tests fail closed.
- Secrets never appear in frontend responses or logs.

### Milestone 6: release

Deliverables:

- User documentation and screenshots.
- Provider licensing and attribution documentation.
- Upgrade/migration handler for panel option schema changes.
- Signed release artifact or documented internal unsigned-plugin installation.
- Compatibility matrix and troubleshooting guide.

Acceptance criteria:

- Fresh install and upgrade paths pass E2E tests.
- Plugin validation passes for the chosen distribution model.
- A new user can add a functioning artwork panel without configuring a datasource.

## 14. Testing Strategy

### Frontend unit tests

- Timer scheduling and absolute deadlines.
- Dashboard rerender and refresh resilience.
- Visibility changes and missed deadlines.
- Option migration.
- Metadata layout and accessibility.
- Empty, loading, partial-failure, and offline states.

### Backend unit and property tests

- Canonical date parsing, including circa and ranged dates.
- Taxonomy synonym and hierarchy mappings.
- Filter fingerprint stability.
- Shuffle unbiasedness and no-duplicate cycle properties.
- Provider query compilation and post-filtering.
- URL allowlist and redirect validation.
- Response size and MIME validation.
- Cache eviction and concurrent request coalescing.

### Provider contract tests

Every provider must pass shared tests using committed, sanitized fixtures:

- Stable provider ID.
- Valid canonical metadata.
- Source link and attribution.
- At least one usable image descriptor.
- Pagination termination.
- Rights mapping.
- Graceful handling of missing artist, date, tags, or image.

Add scheduled live smoke tests with conservative rate limits to detect upstream API drift. Live tests must not be required for ordinary offline unit-test runs.

### Grafana E2E tests

- Install and enable app.
- Add panel without a datasource.
- Configure filters.
- Verify image and metadata change on the plugin timer.
- Trigger dashboard refresh and verify the timer does not restart.
- Reload and verify rotation state resumes.
- Simulate one provider failing.
- Verify Grafana subpath deployments.

## 15. Security, Privacy, and Licensing

- Allowlist all provider API and image hosts in code.
- Do not provide an arbitrary URL/custom API field in version 1.
- Validate redirects, schemes, content types, and response sizes.
- Apply per-provider concurrency and rate limits.
- Store optional API keys only in `secureJsonData`.
- Do not expose secrets or full upstream error bodies to panel viewers.
- Default to public-domain/open-access imagery.
- Preserve the source institution, canonical object link, rights statement, and required attribution.
- Review each provider's API and image terms before enabling it by default.
- Do not permanently redistribute source images; use bounded operational caching.
- Avoid logging user names, dashboard titles, or complete filter payloads unless required for debugging.

## 16. Observability

Expose backend metrics and debug logs for:

- Provider request count, latency, status, and rate-limit response.
- Cache hit/miss/eviction count.
- Catalog build duration and eligible candidate count.
- Image proxy bytes and failures.
- Circuit-breaker state.
- Quarantined candidate count.

The panel editor should show concise provider health and candidate-count information without exposing sensitive operational details to ordinary viewers.

## 17. Explicit Non-Goals for Version 1

- AI or computer-vision classification of artworks.
- Arbitrary user-defined REST APIs or image URLs.
- A general-purpose datasource or query language.
- Permanent image mirroring.
- Perfect subject classification when upstream metadata is incomplete.
- Cross-organization globally synchronized rotation.
- Artwork editing, collection management, or write-back to museum APIs.

## 18. Decisions Required Before Coding

1. **Distribution:** internal unsigned plugin or public Grafana Catalog submission.
2. **Publisher namespace:** determines the permanent plugin IDs.
3. **Rotation scope default:** per panel and Grafana user is recommended.
4. **Catalog cap:** 5,000 eligible works is the proposed initial default.
5. **Licensing policy:** public-domain/open-access only by default, with any broader use requiring explicit opt-in.
6. **Minimum interval:** 10 seconds is recommended to protect providers and avoid excessive image traffic.
7. **Default providers:** Cleveland, SMK, AIC, Met, and V&A are recommended.

## 19. Definition of Done

The first production release is complete when:

- It installs as one Grafana app and exposes an Artwork visualization.
- A user can configure and use the panel without creating a datasource.
- At least five providers work through normalized adapters.
- Images are served through the backend without browser CORS/CORP dependencies.
- Rotation timing is independent of dashboard refresh.
- Successfully displayed artwork does not repeat until the pinned eligible catalog is exhausted.
- Rotation state survives normal dashboard reloads.
- Subject, year, work type, rights, artist-region, and include/exclude filters work consistently.
- Broken providers and images degrade gracefully.
- Security, licensing, unit, contract, E2E, and soak-test acceptance criteria pass.
