# Compatibility matrix

## Support policy

The plugin manifest requires Grafana `>=12.3.0`. The release is an internal, unsigned app plugin with app ID `boden-artwork-app`, nested panel ID `boden-artwork-panel`, executable base `gpx_boden_artwork_app`, and platform binaries named according to Grafana's `<executable>_<goos>_<goarch>[.exe]` convention.

“Tested” below means the named environment was actually exercised, not merely accepted by the manifest or expected to be protocol-compatible.

| Grafana line | Status | Evidence and limitations |
|---|---|---|
| 12.3.x | Grafana 12.3.0 tested on Windows amd64; other patch versions unverified | A production frontend build and Windows amd64 backend were staged in Grafana 12.3.0 on Windows 11 with `root_url = http://127.0.0.1:3000/grafana/` and `serve_from_sub_path = true`. Grafana registered both unsigned plugin IDs, the enabled app health route returned HTTP 200, **Artwork** appeared in the visualization picker, the panel rendered and rotated, and refresh plus browser reload passed. This evidence applies to that exact version, platform, and direct subpath setup; it does not qualify Linux, another 12.3 patch, or an external reverse proxy. |
| Current 12.x after 12.3 | Supported target; unverified | Expected to retain Grafana 12 app/panel and plugin-backend compatibility. Must pass the release checklist below before an organization marks a specific minor version supported. |
| 13.x | Grafana 13.2.1 tested on Windows amd64; other 13.x releases unverified | The same staged production plugin and four-scenario Playwright acceptance used for Grafana 12.3.0 passed on Grafana OSS 13.2.1 under the `/grafana/` subpath: authenticated health with all five providers healthy, datasource-free picker/editor controls, dashboard refresh persistence, and deterministic two-artwork rotation after 60 seconds. This qualifies only Grafana 13.2.1 on Windows amd64 in the direct subpath setup; other Grafana 13 releases, server platforms, and external reverse proxies remain unverified. |
| Earlier than 12.3 | Unsupported | Rejected by the manifest dependency. No backport is planned. |

## Artifact platforms

| Platform | Status |
|---|---|
| Linux amd64 | Primary internal ZIP target. `mage Package` cross-compiles a CGO-disabled backend named `gpx_boden_artwork_app_linux_amd64` and packages it with the frontend. |
| Linux arm64 | Backend can be cross-compiled by `mage BuildAll`; no arm64 release ZIP is produced by the default package target. |
| Windows amd64 | Internal ZIP target for Windows-hosted Grafana, with `gpx_boden_artwork_app_windows_amd64.exe`. Tracked production builds passed live Grafana 12.3.0 and 13.2.1 acceptance on Windows 11 under the `/grafana/` subpath; each release archive still requires checksum and installation qualification. |
| macOS amd64/arm64 | Backend cross-build targets exist; runtime unverified and no default ZIP is produced. |

The frontend is browser code and has no OS-specific binary. The backend executable must match the operating system and architecture of the Grafana server, not the administrator's workstation.

## Verified in the current repository

- Go backend unit, property-style shuffle, provider contract, security, cache/coalescing, metrics, and resource smoke tests.
- Five adapters normalize committed offline fixtures.
- The backend compiles with Go 1.24.1+ and Grafana Plugin SDK `v0.277.0`.
- The frontend production build emits the app manifest, nested panel manifest, app module, and panel module.
- Both unsigned release ZIPs validate required paths, platform-exclusive executable names and mode, IDs, Grafana dependency, nested-panel declaration, referenced assets, deterministic timestamps, and forbidden files.
- The accelerated backend soak harness exercises a 500-item, five-provider catalog, repeated no-duplicate/quarantine shuffle cycles, catalog lookup, and bounded cache eviction.
- Live Grafana 12.3.0 acceptance on Windows amd64 registered the app and nested panel, returned authenticated app health HTTP 200, exposed **Artwork** in the visualization picker, rendered and rotated artwork, and survived dashboard refresh plus browser reload under the `/grafana/` subpath.
- Live Grafana 13.2.1 acceptance on Windows amd64 passed the same four subpath health, picker/editor, refresh-persistence, and deterministic-rotation scenarios. Deterministic screenshots are packaged at `docs/images/grafana13-artwork-picker-editor.png` and `docs/images/grafana13-artwork-rendered-panel.png`.

These checks do not establish that a museum's live API schema is unchanged. Scheduled live smoke tests should remain conservative and separate from ordinary offline CI.

## Opt-in live provider smoke

Run `mage LiveSmoke` only when real upstream traffic is intended. It is deliberately excluded from the offline `mage Test` and `mage Check` targets. The command processes one page of at most five default public-domain candidates per provider, validates one normalized detail record, and downloads one 640-pixel image through the production allowlisted image proxy with MIME validation. It prints one compact result line per provider and never emits upstream payloads or direct image URLs.

The smoke uses the same adapter constructors, API rate limits, image-host allowlist, and proxy path as the Grafana backend. Keep it manual or separately scheduled so upstream availability does not make ordinary unit tests nondeterministic.

## Release qualification checklist

Run this checklist for each Grafana minor version promoted from “unverified” to “tested”:

1. Start a clean Grafana server for the exact version and architecture.
2. Install the entire `boden-artwork-app` directory from the unsigned ZIP.
3. Configure `allow_loading_unsigned_plugins = boden-artwork-app,boden-artwork-panel` and restart Grafana.
4. Enable the Artwork app and confirm `GET /api/plugins/boden-artwork-app/resources/health` returns `status: ok` through Grafana authentication.
5. Add the Artwork panel without selecting a data source.
6. Build a default catalog, display an image, and confirm browser network traffic uses only the Grafana resource endpoint.
7. Exercise filters, hover pause, image fit, transition, and metadata placement.
8. Trigger dashboard refresh and reload; confirm timer and persisted shuffle behavior.
9. Repeat behind the organization's configured Grafana subpath and reverse proxy.
10. Simulate one unavailable provider and confirm healthy providers continue.
11. Inspect backend Prometheus metrics and Grafana logs for failures or leaked secure values.
12. Run the repository E2E suite and record the exact Grafana image digest, browser version, plugin ZIP SHA-256, and result in the release record.

Do not change a row to “tested” based only on successful compilation or manifest validation.
