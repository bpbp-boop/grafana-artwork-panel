# Internal unsigned installation and upgrade

This project is distributed internally as one unsigned Grafana app plugin. The app ID is `boden-artwork-app`; `boden-artwork-panel` is nested inside it and is not installed separately.

The default release archives are:

```text
release/boden-artwork-app-0.1.0-linux-amd64-unsigned.zip
release/boden-artwork-app-0.1.0-windows-amd64-unsigned.zip
```

Each contains a single top-level `boden-artwork-app/` directory, frontend modules, manifests and assets, one backend executable for the named platform, and release documentation. Neither contains a source tree, Node dependencies, a backend for another platform, provider fixtures, or cached museum images.

## Build a reproducible internal ZIP

Prerequisites:

- Node.js 20+
- Yarn 1.22
- Go 1.24.1+
- Mage

From a clean checkout:

```text
yarn install --frozen-lockfile
yarn build
mage Package
```

`mage Package` validates the existing frontend output, cross-compiles CGO-disabled Linux amd64 and Windows amd64 backends with Grafana's required platform-suffixed names, creates one deterministic ZIP per platform, and validates paths, manifests, IDs, minimum Grafana version, nested-panel declaration, referenced assets, executable mode, and forbidden files. It also verifies that no signing `MANIFEST.txt` is present; unsigned status is an archive property, not a `plugin.json` field. Repeating the command with unchanged sources and toolchain produces byte-identical ZIP metadata and content.

For a complete rebuild in one command after dependencies are installed:

```text
mage Release
```

Record the ZIP SHA-256 from the command output or compute it with the organization's approved checksum tool. Transfer the ZIP and checksum through the internal artifact channel. This archive is intentionally unsigned and is not suitable for Grafana Catalog submission.

## Install on Linux

1. Verify the archive checksum.
2. Stop Grafana or stage the plugin outside the live plugin directory.
3. Extract the ZIP into Grafana's plugin directory, normally `/var/lib/grafana/plugins`:

   ```text
   /var/lib/grafana/plugins/boden-artwork-app/plugin.json
   /var/lib/grafana/plugins/boden-artwork-app/gpx_boden_artwork_app_linux_amd64
   /var/lib/grafana/plugins/boden-artwork-app/module.js
   /var/lib/grafana/plugins/boden-artwork-app/panel/plugin.json
   ```

4. Ensure the backend executable is owned/readable by the Grafana service account and has mode `0755`.
5. Configure Grafana to load both unsigned plugin IDs in the app bundle:

   ```ini
   [plugins]
   allow_loading_unsigned_plugins = boden-artwork-app,boden-artwork-panel
   ```

   Equivalent container environment variable:

   ```text
   GF_PLUGINS_ALLOW_LOADING_UNSIGNED_PLUGINS=boden-artwork-app,boden-artwork-panel
   ```

6. Start/restart Grafana and inspect its plugin discovery log. Confirm that it registers both `boden-artwork-app` and `boden-artwork-panel`.
7. Sign in as a Grafana administrator, open Administration → Plugins and data → Plugins, select **Artwork**, and enable the app.
8. Confirm the authenticated health route returns an OK response:

   ```text
   <Grafana base URL>/api/plugins/boden-artwork-app/resources/health
   ```

9. Add the **Artwork** visualization to a dashboard. It does not require a data source or query.

## Install on Windows

Use the Windows amd64 ZIP when Grafana Server itself runs on Windows amd64. Extract its single `boden-artwork-app` directory beneath Grafana's configured plugins directory and confirm this file exists:

```text
<plugins>\\boden-artwork-app\\gpx_boden_artwork_app_windows_amd64.exe
```

Set `allow_loading_unsigned_plugins = boden-artwork-app,boden-artwork-panel` in Grafana's active `custom.ini`/`grafana.ini` (or set `GF_PLUGINS_ALLOW_LOADING_UNSIGNED_PLUGINS`), restart the Windows service or console process, enable the app, and run the same health and panel checks described above. Do not rename the executable: Grafana derives its exact platform filename from the `executable` base in `plugin.json`.

## Docker or Kubernetes

Mount or copy the entire extracted `boden-artwork-app` directory into `/var/lib/grafana/plugins/boden-artwork-app` and set:

```text
GF_PLUGINS_ALLOW_LOADING_UNSIGNED_PLUGINS=boden-artwork-app,boden-artwork-panel
```

The plugin directory must persist across pod/container replacement. An init container can verify the SHA-256, extract into an empty volume, enforce mode `0755` on the backend, and then mount the volume read-only into Grafana. Do not mount only `plugin.json` or only the frontend files.

The default archives target Linux amd64 and Windows amd64. Build and package an architecture-matching executable before deploying to Linux arm64 or another server platform.

## Grafana subpaths and reverse proxies

For a public URL such as `https://example.test/grafana/`, configure Grafana consistently, for example:

```ini
[server]
root_url = https://example.test/grafana/
serve_from_sub_path = true
```

The reverse proxy must preserve the `/grafana` prefix expected by Grafana (or strip it exactly as required by the chosen Grafana configuration) and forward the complete plugin resource path and query string. The panel uses Grafana's backend service client, so working routes resolve under:

```text
https://example.test/grafana/api/plugins/boden-artwork-app/resources/...
```

Do not configure browser access directly to museum API or image hosts. All catalog metadata and image bytes pass through authenticated, same-origin Grafana resource routes.

Validate at least health, capabilities, catalog creation, artwork metadata, and one image while using the public subpath—not only `localhost`.

## Upgrade

1. Read `CHANGELOG.md`, `docs/COMPATIBILITY.md`, and provider/licensing changes.
2. Build or obtain the new ZIP and verify its checksum.
3. Keep a copy of the previous complete plugin directory and ZIP for rollback. Dashboard panel options live in Grafana, not the plugin directory.
4. Stop Grafana.
5. Remove or move the old `boden-artwork-app` directory. Do not overlay releases; stale hashed modules or binaries can survive an overlay.
6. Extract the new single top-level directory and enforce ownership and executable mode.
7. Start Grafana, inspect startup logs, confirm health/capabilities, and open an existing Artwork panel.
8. Exercise catalog creation and image delivery before completing the rollout.

In-memory metadata, snapshot, circuit, and image caches are intentionally lost on backend restart. Rotation state stored through Grafana user storage/browser fallback is independent of the plugin directory. A changed normalized filter or catalog revision can correctly start a new cycle.

## Rollback

Stop Grafana, replace the whole plugin directory with the previous verified release, and restart. Recheck the backend health route and an existing panel. If panel option schemas changed in a future release, consult that release's migration notes before rollback.

## App configuration

Defaults require no API keys. Administrators can enable/disable providers and change bounded image cache/response limits. Optional secrets, when introduced for non-default adapters, must be entered through Grafana secure JSON settings and must never be put in dashboard JSON, environment-visible frontend settings, or panel options.

Review `docs/LICENSING.md` before enabling providers in a commercial environment. The V&A provider in particular may require disabling or separate permission depending on deployment context.

## Uninstall

Remove Artwork panels or leave their dashboard JSON for later restoration, disable the app, stop Grafana, remove the `boden-artwork-app` directory, and restart. No museum images are permanently stored by the plugin; bounded in-memory caches disappear with the backend process.
