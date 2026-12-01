# Troubleshooting

## Plugin does not appear

1. Confirm the extracted directory is exactly `<plugins>/boden-artwork-app/plugin.json`; an extra ZIP directory level is a common cause.
2. Confirm `plugin.json` contains `id: boden-artwork-app`, `backend: true`, and `executable: gpx_boden_artwork_app`.
3. Allow both plugin IDs in the unsigned app bundle:
   - `allow_loading_unsigned_plugins = boden-artwork-app,boden-artwork-panel` in `grafana.ini`, or
   - `GF_PLUGINS_ALLOW_LOADING_UNSIGNED_PLUGINS=boden-artwork-app,boden-artwork-panel`.
4. Restart Grafana after changing the plugin directory or unsigned-plugin setting.
5. Verify the platform binary exists and matches Grafana's required name: `gpx_boden_artwork_app_linux_amd64` on Linux amd64 or `gpx_boden_artwork_app_windows_amd64.exe` on Windows amd64. On Unix, it must also be executable. `exec format error` means the wrong OS/architecture was installed.
6. Read the Grafana server log for plugin discovery, signature, permission, and backend process errors. Confirm that it permits and registers both `boden-artwork-app` and `boden-artwork-panel`.

## App appears but Artwork is missing from the visualization picker

- Verify `panel/plugin.json` and `panel/module.js` are present inside the app directory.
- Enable the **Artwork** app under Administration → Plugins and data → Plugins.
- Hard-refresh the browser after replacing a development build.
- Do not install the nested panel as a second top-level plugin directory.

## Backend health or resources return 404

The authenticated endpoint is:

```text
<Grafana base URL>/api/plugins/boden-artwork-app/resources/health
```

A working response contains `status`, `version`, and provider health. A 404 commonly means the app is disabled, the plugin directory is wrong, or a reverse proxy removed Grafana's subpath before routing.

For a deployment under `/grafana`, the public route is:

```text
https://example.test/grafana/api/plugins/boden-artwork-app/resources/health
```

Set Grafana's `root_url` and `serve_from_sub_path` consistently. The panel uses Grafana's backend service client and must not hard-code `/api` at the domain root. Preserve the full path and query string in the reverse proxy.

A 401 or 403 is normally Grafana authentication/authorization, not museum CORS. Test while signed in or use an authenticated administrative request.

## Backend will not start

- `permission denied` on Unix: restore executable mode (for Linux amd64, `chmod 0755 gpx_boden_artwork_app_linux_amd64`) and check mount options.
- `exec format error`: install a binary for the Grafana server's OS and CPU.
- repeated plugin process exits: inspect the first backend error in Grafana logs; later messages are often restart noise.
- missing executable: reinstall the whole ZIP instead of copying only JavaScript files.
- container deployment: ensure the plugin directory and executable remain visible inside the Grafana container after restart.

## Catalog is empty

The default policy requires a usable image and affirmative public-domain/open-access metadata. An empty result can be legitimate.

1. Open the panel editor preview and inspect per-provider counts and warnings.
2. Temporarily remove subject, date, work-type, country/region, orientation, and minimum-dimension constraints one group at a time.
3. Records with unknown rights fail the default public-domain-only filter. Broader use requires an explicit opt-out and an operator rights review.
4. `match all` include tags is substantially narrower than `match any`.
5. Minimum image dimensions exclude providers that do not publish dimensions unless incomplete metadata is allowed.
6. Check `/resources/capabilities` for disabled providers and provider health.
7. A catalog build has a 20-second upstream work budget. If the requested limit cannot be filled safely within that budget, the backend returns the eligible partial catalog with `truncated: true` and a warning instead of holding the Grafana request indefinitely.

Do not solve a sparse result by disabling the rights filter without reviewing `docs/LICENSING.md`.

## Provider is unavailable or the circuit is open

Each provider has independent request limiting and a circuit breaker. After repeated failures the circuit opens for approximately one minute; healthy providers continue. The half-open probe closes the circuit after a successful response.

- HTTP 429: reduce catalog churn and panel count. A provider can impose a stricter limit than documented.
- timeout/DNS/TLS failure: verify the Grafana host can resolve and connect to the provider's API and image hosts over HTTPS.
- schema/JSON error: run the offline provider contract suite, then a single conservative live request and compare the upstream schema.
- V&A: its published guidance requests no more than one API request per second and 3,000/day. Disable the provider if the deployment cannot meet its terms.

Prometheus metrics use the `grafana_artwork_` prefix. Useful series include provider request outcomes/durations, rate-limit wait, circuit state, catalog candidates, image failures, quarantines, and cache operations.

## Images do not load

The image endpoint accepts only provider and artwork IDs. The backend then enforces provider-owned host allowlists, HTTPS, public DNS addresses, redirect revalidation, timeouts, response-size limits, and raster image MIME types.

- `image_failed` with a security/host error: the provider changed its image host or redirect chain. Review the institution's official endpoint before changing code; never add a user-supplied host or broad wildcard.
- MIME error: the upstream returned HTML/XML, often an error or rate-limit page, instead of an image.
- size error: the image exceeded the configured maximum (25 MiB by default).
- AIC/SMK/V&A IIIF error: verify the provider's current IIIF syntax and ensure the requested width does not exceed the known source width.
- a previously broken image is skipped for the current cycle; it is not retried rapidly.

Browser requests should target the Grafana plugin resource URL, not museum image hosts. Direct museum requests indicate a frontend integration regression.

## Rotation repeats, resets, or advances too quickly

- The no-duplicate guarantee applies to successfully displayed items in one pinned catalog revision.
- Failed candidates are quarantined and therefore do not count as displayed.
- A filter change creates a new fingerprint and rotation scope.
- State is scoped by Grafana user, dashboard UID, panel ID, and filter fingerprint. A different user or duplicated panel has independent state.
- Browser storage restrictions or cleared site data can remove the fallback state when Grafana user storage is unavailable.
- Dashboard refresh must not control the timer. If refresh resets the deadline, capture the panel options, storage availability, and browser console output.
- Returning from a hidden tab advances at most once; missed intervals are not replayed.

## High memory use

Defaults are bounded: 10,000 catalog-admitted metadata entries for 6 hours, 256 catalog snapshots for 6 hours, and 256 MiB of image bytes for 24 hours. The browser cache is separate. The image endpoint does not perform arbitrary provider-object lookups: an object must first have been admitted to a recent catalog.

- Check `grafana_artwork_cache_operations_total` for hit/miss/eviction behavior.
- Lower `imageCacheMiB` in app configuration, but not below 16 MiB.
- Avoid setting many panels to the minimum 10-second interval.
- An increasing process footprint with stable cache sizes needs a heap/profile investigation; do not disable eviction.

## Attribution or rights look wrong

Capture provider ID, provider object ID, canonical object URL, displayed credit, and the current upstream record. Provider metadata is best-effort and can change. Disable the affected provider while correcting a mapping. Do not edit normalized metadata to imply broader rights than the institution supplies.

## Secure settings and logs

Optional keys belong only in Grafana `secureJsonData`. Resource responses and metrics must never include their values. If a secret appears in logs, rotate it, remove the log material, and treat the event as a security incident.

## Diagnostic commands

From the repository:

```text
go test ./cmd/... ./data/... ./pkg/... ./tests/soak
go vet ./cmd/... ./data/... ./pkg/... ./tests/soak
mage Soak
mage Package
```

From a running Grafana deployment, check the app's health and capabilities through the authenticated plugin resource routes. Include Grafana version, server OS/architecture, plugin ZIP checksum, relevant provider, and sanitized backend log lines in an incident report.
