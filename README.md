# Grafana Artwork

Grafana Artwork is an internal, unsigned Grafana app plugin (`boden-artwork-app`) that includes a datasource-free Artwork visualization (`boden-artwork-panel`). It rotates open-access artwork from the Cleveland Museum of Art, SMK, Art Institute of Chicago, The Met, and Victoria and Albert Museum.

## Requirements

- Grafana 12.3.0 or newer per the manifest; live acceptance is verified on Grafana 12.3.0 and 13.2.1 for Windows amd64
- Node.js 20 and Yarn 1.22 for development
- Go 1.24.1+ and Mage for the backend
- A Grafana server with unsigned plugins enabled for `boden-artwork-app,boden-artwork-panel`

## Install for development

```sh
yarn install
yarn build
mage Build
```

Copy or mount the complete `dist` directory into Grafana's plugins directory. `mage Build` uses Grafana's required platform-suffixed backend name. Enable unsigned plugin IDs `boden-artwork-app,boden-artwork-panel` in the server configuration and restart Grafana. The app configuration page does not require API keys. Add **Artwork** from the visualization picker; no datasource or query is needed.

## Panel behavior

The editor provides provider, subject, work-type, date (including BCE), rights, artist, country/region, orientation, dimension, incomplete-metadata, include/exclude-tag, weighting, and display controls. Filtering is normalized by the backend and provider limitations are reported as best-effort.

Artwork metadata and the image are treated as one atomic record. Images are always fetched from the Grafana plugin resource endpoint; upstream museum URLs are never exposed to browser image requests. The panel preloads and decodes the next image, retains the current image while a replacement fails, and quarantines broken records.

A one-shot absolute deadline timer is independent of dashboard refresh and React rerenders. Rotation uses a Fisher–Yates shuffle bag, does not repeat successfully displayed records within a catalog cycle, avoids the previous cycle's final record as the next cycle's first record, and persists per-user state in Grafana user storage. A browser-local fallback is used only when user storage is unavailable.

## Development commands

```sh
yarn lint
yarn typecheck
yarn test
yarn build
yarn e2e
```

`yarn e2e` expects `GRAFANA_URL` (default `http://localhost:3000`) and a Grafana instance configured with the unsigned plugin. The Playwright workflow provisions the app/panel through Grafana's UI and uses the backend's fixture mode where available.

## Grafana compatibility acceptance

Grafana OSS 13.2.1 is the current stable Grafana 13 entry shown by the [official Grafana download page](https://grafana.com/grafana/download?edition=oss&platform=windows) (release date September 1, 2026). The selected Windows 64-bit standalone artifact was [`grafana_13.2.1_33191028959_windows_amd64.tar.gz`](https://dl.grafana.com/grafana/release/13.2.1/grafana_13.2.1_33191028959_windows_amd64.tar.gz), SHA256 `b6d7060b8d133930742a9326a6065f90e629b173188e041696856b337754a02b`. It was provisioned alongside the existing Grafana 12.3.0 standalone installation under `dist/grafana-13.2.1/`.

Both Windows amd64 servers were run with the `/grafana/` subpath, the staged unsigned plugin, and separate SQLite data directories. The plugin health endpoint returned `status: ok` with all five configured providers (`artic`, `cleveland`, `met`, `smk`, and `vam`) reported `healthy` on both versions.

The same full Playwright command, `corepack yarn e2e`, was run with `GRAFANA_URL=http://127.0.0.1:3001/grafana` on Grafana 13.2.1 and `GRAFANA_URL=http://127.0.0.1:3002/grafana` on Grafana 12.3.0. Each run completed with **4 passed**: subpath health, datasource-free Artwork picker/editor controls, dashboard refresh persistence, and deterministic two-artwork rotation after the configured 60-second duration. The test helper selects the visible Grafana entry flow (`Add visualization`/datasource close/`Change visualization` or `Panel`/`Configure visualization`/`All visualizations`) without checking a version string.

Deterministic acceptance screenshots are checked in at:

- `docs/images/grafana13-artwork-picker-editor.png`
- `docs/images/grafana13-artwork-rendered-panel.png`

## Security and licensing

This is an internal unsigned distribution. The backend allowlists provider hosts, validates IDs and image responses, and enforces bounded caches and timeouts. The panel defaults to public-domain/open-access records. Museum source links, rights statements, and attribution are retained in each record.
