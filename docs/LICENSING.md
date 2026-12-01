# Provider, image, and attribution policy

This document describes the upstream collection content used by the Artwork app. It is not legal advice and does not replace an institution's current terms or the rights statement attached to an individual record. The operator is responsible for confirming that its deployment and display context are permitted.

## Application policy

- The default filter is **public-domain/open-access only**. Records with a false or unknown reusable/public-domain flag are excluded by default.
- The app does not acquire ownership of museum metadata or images. Each artwork keeps its institution, canonical object page, credit line, and upstream rights statement.
- Images are requested on demand from the institution through the Grafana backend. The browser never receives an arbitrary upstream URL.
- The backend keeps only bounded operational caches: catalog-admitted metadata and catalog snapshots for 6 hours, and images normally for 24 hours. It does not create a permanent image archive.
- The panel displays the mapped institution attribution and, when supplied, the record credit line and rights label. Hiding optional presentation metadata does not remove the operator's obligation to provide any credit required by the source.
- An upstream `public domain`, `CC0`, or `image_reuse` flag is evidence supplied by that institution, not a warranty from this project. Third-party rights, privacy, publicity, trademark, cultural-property, and contractual restrictions can still apply.
- Commercial operators must review each provider below. In particular, V&A API and image use is not generally open for commercial use without permission.

## Cleveland Museum of Art (`cleveland`)

| Item | Policy |
|---|---|
| Metadata API | `https://openaccess-api.clevelandart.org/api/artworks/` |
| Image origin | `openaccess-cdn.clevelandart.org` |
| Selection signal | The adapter requests `cc0=1` when open-access-only is enabled and maps `open_access`/`share_license_status`. |
| Display credit | `Cleveland Museum of Art`, followed by the record credit line when present. |
| Project behavior | Only records with a usable image are catalogued. The canonical link is restricted to `https://www.clevelandart.org/`. |

CMA states that high-resolution images of public-domain artworks and collection data made available through its Open Access program use a Creative Commons Zero (CC0) designation and may be downloaded, shared, remixed, and reused without permission. Review the current [CMA Open Access policy](https://www.clevelandart.org/open-access), the [CMA Open Access API](https://openaccess-api.clevelandart.org/), the record's rights fields, and [CC0 1.0](https://creativecommons.org/publicdomain/zero/1.0/).

## SMK — National Gallery of Denmark (`smk`)

| Item | Policy |
|---|---|
| Metadata API | `https://api.smk.dk/api/v1/art/search/` |
| Image origin | `iip.smk.dk` IIIF images |
| Selection signal | The adapter maps the record's `public_domain` and `rights` values; unknown public-domain status is excluded by the default filter. |
| Display credit | `SMK — National Gallery of Denmark`, followed by the supplied credit line when present. |
| Project behavior | IIIF requests are sized to the requested panel width and never enlarged past a known source width. |

SMK Open is the institution's program for making collection data and reusable digitized works available. Rights can differ by object and image, so the record's `public_domain` and rights fields remain authoritative. Review [SMK Open](https://www.smk.dk/en/article/smk-open/), the [SMK API documentation](https://api.smk.dk/api/v1/docs/), and the linked object record before reuse outside the dashboard.

## Art Institute of Chicago (`artic`)

| Item | Policy |
|---|---|
| Metadata API | `https://api.artic.edu/api/v1/artworks` and `/artworks/search` |
| Image origin | `www.artic.edu/iiif/2` |
| Selection signal | The adapter requests `is_public_domain=true` when the default policy is active and maps `is_public_domain`, `copyright_notice`, and `credit_line`. |
| Display credit | `Art Institute of Chicago`, followed by the record credit line when present. AIC's IIIF manifests use “Digital image courtesy of the Art Institute of Chicago.” |
| Project behavior | Uses AIC's recommended IIIF width form and caps requests at the known source width to avoid greater-than-100% scaling. |

AIC's API documentation says artwork response data is generally CC0 except identified fields such as `description`, which can be CC BY 4.0 and remains subject to artic.edu terms. AIC recommends using only images marked public domain and warns that the presence of an image on its IIIF service does not itself establish permission. The app does not use the description field and defaults to `is_public_domain=true`. Review the [AIC API licensing and image guidance](https://api.artic.edu/docs/), [AIC terms](https://www.artic.edu/terms), [CC0 1.0](https://creativecommons.org/publicdomain/zero/1.0/), and [CC BY 4.0](https://creativecommons.org/licenses/by/4.0/).

AIC asks API scrapers to self-throttle, cache responses, request only necessary fields, and avoid parallel scraping. The adapter requests an explicit field list and the backend governs each upstream request.

## The Metropolitan Museum of Art (`met`)

| Item | Policy |
|---|---|
| Metadata API | `https://collectionapi.metmuseum.org/public/collection/v1/` |
| Image origin | `images.metmuseum.org` |
| Selection signal | The adapter requests `isPublicDomain=true` under the default policy and maps `isPublicDomain` and `rightsAndReproduction`. |
| Display credit | `The Metropolitan Museum of Art`, followed by the record credit line when present. |
| Project behavior | Every object hydration request is independently rate-limited. Canonical links are restricted to `https://www.metmuseum.org/`. |

The Met states that its selected Open Access datasets are released under CC0 and that its API provides corresponding high-resolution JPEG images when those images are available under Open Access. The API can also describe works under copyright, so the app requires `isPublicDomain` by default. Review the [Met Collection API and Open Access statement](https://metmuseum.github.io/), the [Met Open Access repository](https://github.com/metmuseum/openaccess), the current Met terms linked from those pages, and [CC0 1.0](https://creativecommons.org/publicdomain/zero/1.0/).

## Victoria and Albert Museum (`vam`)

| Item | Policy |
|---|---|
| Metadata API | `https://api.vam.ac.uk/v2/` |
| Image origin | `framemark.vam.ac.uk` IIIF images |
| Selection signal | The adapter requests `image_reuse=1` under the default policy and maps the record's `image_reuse` and rights fields. |
| Display credit | `Victoria and Albert Museum`, followed by the record credit line when present. The V&A's stated image credit is “© Victoria and Albert Museum, London” unless otherwise specified. |
| Project behavior | Uses the API-provided image reference, requests a bounded IIIF width, caches for 24 hours (well below the four-week API maximum), and does not permanently mirror images. |

The V&A API guide makes collections data and images subject to the V&A website terms. Those terms currently describe API use as non-commercial personal and educational use, require commercial users to contact V&A Images, request no more than 3,000 calls/day and no more than one request/second, limit API content caching to four weeks, require use of the API image URL rather than a permanent local copy, and impose image credit and reuse conditions. `image_reuse=true` does not waive those contractual terms.

An internal business dashboard can still be a commercial context. Disable `vam` unless the deployment fits the published terms or the operator has permission. Review the [V&A Collections API guide](https://developers.vam.ac.uk/guide/v2/welcome.html), [V&A website and API terms, especially sections 3, 5, and 9](https://www.vam.ac.uk/info/va-websites-terms-conditions), and the individual object record. Commercial-use enquiries are directed by the V&A to `vaimages@vam.ac.uk`.

## Reporting rights concerns

Disable an affected provider in the app configuration, preserve the provider ID and object ID, and contact the source institution using the contact route in its current terms. Do not copy a disputed image out of Grafana's operational cache. This project can remove or correct an adapter mapping, but only the institution or rights holder can clarify the underlying content rights.
