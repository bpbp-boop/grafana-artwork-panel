#!/usr/bin/env python3
"""
Offline public-domain catalog pack harvester for Grafana Artwork Panel.

Generates compact, verified .json.gz catalog packs in data/packs/:
  1. aus-heritage.json.gz       - Australian State Libraries & Galleries (Wikimedia GLAM)
  2. nga.json.gz                - National Gallery of Art, Washington (official CC0 Open Data + IIIF)
  3. wikimedia-classics.json.gz - Classic European, British & American Museum Collections (Wikimedia)

All harvested records are strictly public domain / CC0, verified for valid HTTPS
image URLs, minimum dimensions, clean canonical work types, subjects, dates,
artist countries, and institutional attribution.
"""

import csv
import gzip
import html
import io
import json
import os
import pathlib
import re
import sys
import time
import urllib.parse
import urllib.request

ROOT = pathlib.Path(__file__).resolve().parent.parent
PACKS_DIR = ROOT / "data" / "packs"
USER_AGENT = "GrafanaArtworkPanelHarvester/0.2 (+https://github.com/bpbp-boop/grafana-artwork-panel)"

COMMONS_API = "https://commons.wikimedia.org/w/api.php"
NGA_BASE = "https://raw.githubusercontent.com/NationalGalleryOfArt/opendata/main/data"

TAG_RE = re.compile(r"<[^>]+>")
YEAR_RE = re.compile(r"\b(1[0-9]{3}|20[0-2][0-9])\b")


def strip_html(text: str) -> str:
    if not text:
        return ""
    cleaned = html.unescape(TAG_RE.sub(" ", text))
    return " ".join(cleaned.split()).strip()


def http_get_json(url: str, retries: int = 3) -> dict:
    for attempt in range(retries):
        try:
            req = urllib.request.Request(url, headers={"User-Agent": USER_AGENT, "Accept": "application/json"})
            with urllib.request.urlopen(req, timeout=30) as resp:
                return json.loads(resp.read().decode("utf-8"))
        except Exception as exc:
            if attempt + 1 == retries:
                print(f"  WARN: GET failed for {url[:100]}: {exc}", file=sys.stderr)
                return {}
            time.sleep(1.5 * (attempt + 1))
    return {}


def http_get_text(url: str, retries: int = 3) -> str:
    for attempt in range(retries):
        try:
            req = urllib.request.Request(url, headers={"User-Agent": USER_AGENT})
            with urllib.request.urlopen(req, timeout=60) as resp:
                return resp.read().decode("utf-8", errors="replace")
        except Exception as exc:
            if attempt + 1 == retries:
                raise
            time.sleep(2.0 * (attempt + 1))
    return ""


SUBJECT_RULES = [
    ("vessel", [
        "ship", "ships", "boat", "boats", "frigate", "barque", "bark", "brig",
        "schooner", "clipper", "steamer", "steamship", "tall ship", "sailing",
        "warship", "galleon", "lugger", "yacht", "cutter", "man-of-war", "fleet",
        "vessel", "ferry", "barge", "gondola", "smack", "ketch", "corvette",
    ]),
    ("harbour", [
        "harbour", "harbor", "port ", " port", "quay", "wharf", "dock", "docks",
        "pier", "jetty", "marina", "anchorage", "cove", "bay", "estuary",
        "circular quay", "port jackson", "sydney cove", "port phillip",
    ]),
    ("maritime", [
        "seascape", "marine", "sea ", " sea", "ocean", "naval", "maritime",
        "shipwreck", "wreck", "waves", "storm at sea", "lighthouse", "strait",
    ]),
    ("coast", [
        "coast", "coastal", "shore", "beach", "cliff", "cliffs", "headland",
        "seashore", "seaside", "promontory",
    ]),
    ("city", [
        "city", "cityscape", "street", "boulevard", "avenue", "square", "plaza",
        "canal", "venice", "london", "paris", "sydney", "melbourne", "adelaide",
        "hobart", "brisbane", "perth", "amsterdam", "dresden", "rome", "florence",
        "new york", "boston", "chicago", "skyline", "metropolis", "thames",
    ]),
    ("town", [
        "town", "townscape", "market", "goldfield", "mining", "settlement",
        "launceston", "ballarat", "bendigo", "geelong", "parramatta", "bathurst",
        "fremantle", "newcastle", "daylesford", "goulburn",
    ]),
    ("village", ["village", "hamlet", "cottage", "farmhouse"]),
    ("architecture", [
        "cathedral", "church", "abbey", "castle", "palace", "bridge", "ruins",
        "fort", "fortress", "tower", "architecture", "courtyard", "monument",
        "building", "hall", "station", "mill", "windmill", "prison", "gaol",
    ]),
    ("mountain", ["mountain", "mountains", "alps", "alpine", "peak", "range", "highlands", "mount ", "mt "]),
    ("river", ["river", "riverbank", "stream", "creek", "yarra", "hawkesbury", "murray", "tamar", "derwent", "hudson", "seine", "thames", "rhine"]),
    ("pastoral", ["pastoral", "pasture", "meadow", "harvest", "plough", "shepherd", "farm", "rural", "countryside", "cattle", "sheep", "flock"]),
    ("landscape", [
        "landscape", "valley", "forest", "woods", "trees", "bush", "outback",
        "plains", "hills", "lake", "waterfall", "gorge", "view of", "view from",
        "panorama", "scenery", "sunset", "sunrise", "moonlight", "winter", "autumn",
        "spring", "summer", "park", "garden", "heath", "moor",
    ]),
    ("portrait", [
        "portrait", "self-portrait", "self portrait", "bust of", "head of ",
        "study of a head", "study of a man", "study of a woman", "miniature portrait",
    ]),
    ("still-life", ["still life", "still-life", "nature morte", "flowers", "bouquet", "vase of", "fruit"]),
    ("animal", ["horse", "horses", "dog", "dogs", "cat", "bird", "birds", "lion", "deer", "stag", "bull", "cow", "wildlife"]),
    ("historical-scene", ["battle", "landing", "expedition", "coronation", "proclamation", "foundation of", "convict", "gold rush", "historical", "history"]),
    ("religious", ["madonna", "virgin and child", "crucifixion", "annunciation", "nativity", "saint ", "st. ", "christ", "jesus", "apostle", "altarpiece", "angel", "biblical"]),
    ("mythological", ["mytholog", "venus", "apollo", "diana", "jupiter", "nymph", "hercules", "mercury", "orpheus", "bacchus"]),
]


def infer_subjects(text: str, extra_subjects: list[str] | None = None) -> list[str]:
    lower = " " + re.sub(r"[-_/]+", " ", text.lower()) + " "
    found = set(extra_subjects or [])
    for canonical, keywords in SUBJECT_RULES:
        for kw in keywords:
            if len(kw) <= 4 and not kw.startswith(" ") and not kw.endswith(" "):
                if f" {kw} " in lower:
                    found.add(canonical)
                    break
            elif kw in lower:
                found.add(canonical)
                break
    return sorted(found)


def parse_year_range(date_str: str) -> tuple[int | None, int | None]:
    if not date_str:
        return None, None
    years = [int(y) for y in YEAR_RE.findall(date_str)]
    years = [y for y in years if 1000 <= y <= 2026]
    if not years:
        return None, None
    return min(years), max(years)


def is_public_domain_meta(ext: dict) -> tuple[bool, str]:
    lic = strip_html((ext.get("LicenseShortName") or {}).get("value", ""))
    usage = strip_html((ext.get("UsageTerms") or {}).get("value", ""))
    combined = f"{lic} {usage}".lower()
    if any(tok in combined for tok in ("public domain", "cc0", "pd-", "no known copyright", "public-domain")):
        return True, lic or "Public domain"
    return False, lic


def clean_commons_title(file_title: str, ext: dict) -> str:
    obj_name = strip_html((ext.get("ObjectName") or {}).get("value", ""))
    if obj_name and 2 <= len(obj_name) <= 180:
        return obj_name
    base = file_title
    if base.startswith("File:"):
        base = base[5:]
    base = re.sub(r"\.[A-Za-z0-9]{2,5}$", "", base)
    base = base.replace("_", " ")
    # Strip leading "StateLibQld 1 12345 " prefixes for cleaner titles
    base = re.sub(r"^StateLibQld\s+\d+\s+\d+\s+", "", base)
    return base.strip()[:180] or "Untitled"


def parse_commons_pages(
    pages: dict,
    source_label: str,
    default_country: str = "",
    default_attribution: str = "",
    default_work_types: list[str] | None = None,
    default_subjects: list[str] | None = None,
    max_year: int | None = None,
) -> list[dict]:
    records: list[dict] = []
    for page_id, page in pages.items():
        infos = page.get("imageinfo") or []
        if not infos:
            continue
        info = infos[0]
        mime = (info.get("mime") or "").lower()
        if mime not in ("image/jpeg", "image/png"):
            continue
        width = int(info.get("width") or 0)
        height = int(info.get("height") or 0)
        if max(width, height) < 750 or min(width, height) < 380:
            continue

        ext = info.get("extmetadata") or {}
        pd, rights_label = is_public_domain_meta(ext)
        if not pd:
            continue

        thumb_url = info.get("thumburl") or ""
        orig_url = info.get("url") or ""
        image_url = thumb_url if (thumb_url.startswith("https://upload.wikimedia.org/") and width > 1600) else orig_url
        if not image_url.startswith("https://upload.wikimedia.org/"):
            continue
        out_w = int(info.get("thumbwidth") or width) if image_url == thumb_url else width
        out_h = int(info.get("thumbheight") or height) if image_url == thumb_url else height

        file_title = page.get("title") or ""
        title = clean_commons_title(file_title, ext)
        lower_title = title.lower()
        if any(bad in lower_title for bad in (
            "book cover", "title page", "newspaper", "advertisement", "signature",
            "grave", "gravestone", "plaque", "diagram", "chart ", "map of ", "logo",
            "coat of arms", "frontispiece", "stamp ", "postage", "banknote", "coin ",
        )):
            continue

        artist = strip_html((ext.get("Artist") or {}).get("value", ""))
        if len(artist) > 90:
            artist = artist.split("(")[0].split(",")[0].strip()[:80]
        date_display = strip_html((ext.get("DateTimeOriginal") or {}).get("value", ""))
        if len(date_display) > 40:
            m = YEAR_RE.findall(date_display)
            date_display = m[0] if m else ""
        y_start, y_end = parse_year_range(date_display)
        if y_start is None:
            y_start, y_end = parse_year_range(title)
            if y_start and not date_display:
                date_display = str(y_start)
        if max_year and y_start and y_start > max_year:
            continue

        desc = strip_html((ext.get("ImageDescription") or {}).get("value", ""))[:300]
        credit = strip_html((ext.get("Credit") or {}).get("value", ""))[:140]
        institution = strip_html((ext.get("Institution") or {}).get("value", ""))[:120]

        work_types = list(default_work_types or [])
        wt_blob = f"{source_label} {title} {desc}".lower()
        if not work_types:
            if any(k in wt_blob for k in ("watercolour", "watercolor", "oil on", "painting", "paintings", "gouache", "pastel")):
                work_types = ["painting"]
            elif any(k in wt_blob for k in ("drawing", "sketch", "pencil", "charcoal", "ink")):
                work_types = ["drawing"]
            elif any(k in wt_blob for k in ("engraving", "lithograph", "etching", "woodcut", "print")):
                work_types = ["print"]
            elif any(k in wt_blob for k in ("photograph", "albumen", "gelatin silver", "glass negative", "photo")):
                work_types = ["photograph"]
            else:
                work_types = ["painting"]

        subjects = infer_subjects(f"{title} {desc} {source_label}", default_subjects)
        attribution = default_attribution or institution or credit or "Wikimedia Commons"
        source_url = info.get("descriptionurl") or f"https://commons.wikimedia.org/wiki/{urllib.parse.quote(file_title.replace(' ', '_'))}"
        rec_id = f"wm-{page_id}"
        countries = [default_country] if default_country else []
        places = [default_country] if default_country else []

        records.append({
            "id": rec_id,
            "title": title,
            "artist": artist,
            "artistCountries": countries,
            "dateDisplay": date_display,
            "yearEarliest": y_start,
            "yearLatest": y_end,
            "workTypes": work_types,
            "subjects": subjects,
            "tags": [source_label],
            "places": places,
            "publicDomain": True,
            "rightsLabel": rights_label,
            "sourceUrl": source_url,
            "attribution": attribution,
            "imageUrl": image_url,
            "imageKind": "direct",
            "width": out_w,
            "height": out_h,
        })
    return records


def fetch_commons_category(
    category: str,
    limit: int,
    default_country: str = "",
    default_attribution: str = "",
    default_work_types: list[str] | None = None,
    default_subjects: list[str] | None = None,
    max_year: int | None = None,
) -> list[dict]:
    records: list[dict] = []
    gcmcontinue = None
    fetched_pages = 0
    max_requests = max(2, (limit // 35) + 2)

    while len(records) < limit and fetched_pages < max_requests:
        params = {
            "action": "query",
            "format": "json",
            "generator": "categorymembers",
            "gcmtitle": f"Category:{category}",
            "gcmtype": "file",
            "gcmlimit": "50",
            "prop": "imageinfo",
            "iiprop": "url|size|mime|extmetadata",
            "iiurlwidth": "1600",
        }
        if gcmcontinue:
            params["gcmcontinue"] = gcmcontinue
        url = COMMONS_API + "?" + urllib.parse.urlencode(params)
        data = http_get_json(url)
        fetched_pages += 1
        pages = (data.get("query") or {}).get("pages") or {}
        if not pages:
            break
        batch = parse_commons_pages(
            pages, category.replace("_", " "), default_country, default_attribution,
            default_work_types, default_subjects, max_year,
        )
        records.extend(batch[: max(0, limit - len(records))])
        gcmcontinue = (data.get("continue") or {}).get("gcmcontinue")
        if not gcmcontinue:
            break
        time.sleep(0.12)

    return records


def fetch_commons_search(
    query: str,
    label: str,
    limit: int,
    default_country: str = "",
    default_attribution: str = "",
    default_work_types: list[str] | None = None,
    default_subjects: list[str] | None = None,
    max_year: int | None = None,
) -> list[dict]:
    records: list[dict] = []
    gsroffset = 0
    fetched_pages = 0
    max_requests = max(2, (limit // 35) + 2)

    while len(records) < limit and fetched_pages < max_requests:
        params = {
            "action": "query",
            "format": "json",
            "generator": "search",
            "gsrsearch": query,
            "gsrnamespace": "6",
            "gsrlimit": "50",
            "gsroffset": str(gsroffset),
            "prop": "imageinfo",
            "iiprop": "url|size|mime|extmetadata",
            "iiurlwidth": "1600",
        }
        url = COMMONS_API + "?" + urllib.parse.urlencode(params)
        data = http_get_json(url)
        fetched_pages += 1
        pages = (data.get("query") or {}).get("pages") or {}
        if not pages:
            break
        batch = parse_commons_pages(
            pages, label, default_country, default_attribution,
            default_work_types, default_subjects, max_year,
        )
        records.extend(batch[: max(0, limit - len(records))])
        cont = (data.get("continue") or {}).get("gsroffset")
        if cont is None:
            break
        gsroffset = int(cont)
        time.sleep(0.12)

    return records


def build_aus_heritage_pack() -> dict:
    print("Harvesting Australian Libraries & Galleries pack (aus-heritage)...")
    sources = [
        # State Libraries & National Library of Australia on Wikimedia Commons
        ("Paintings_in_the_State_Library_of_New_South_Wales", 180, "AU", "State Library of New South Wales", ["painting"], []),
        ("Watercolours_in_the_State_Library_of_New_South_Wales", 160, "AU", "State Library of New South Wales", ["painting"], []),
        ("Paintings_in_the_State_Library_of_Victoria", 120, "AU", "State Library of Victoria", ["painting"], []),
        ("Watercolours_in_the_State_Library_of_Victoria", 100, "AU", "State Library of Victoria", ["painting"], []),
        ("Paintings_in_the_National_Library_of_Australia", 150, "AU", "National Library of Australia", ["painting"], []),
        ("Watercolours_in_the_National_Library_of_Australia", 150, "AU", "National Library of Australia", ["painting"], []),
        ("Drawings_in_the_National_Library_of_Australia", 80, "AU", "National Library of Australia", ["drawing"], []),
        ("Historical_images_of_Queensland_from_the_State_Library_of_Queensland", 100, "AU", "State Library of Queensland", [], ["historical-scene"]),
        ("Images_from_the_State_Library_of_South_Australia", 80, "AU", "State Library of South Australia", [], ["historical-scene"]),
        ("Images_from_the_State_Library_of_Western_Australia", 60, "AU", "State Library of Western Australia", [], ["historical-scene"]),
        ("Images_from_Libraries_Tasmania", 60, "AU", "Libraries Tasmania", [], ["historical-scene"]),
        # Australian State & National Galleries
        ("Paintings_in_the_Art_Gallery_of_New_South_Wales", 180, "AU", "Art Gallery of New South Wales", ["painting"], []),
        ("Paintings_in_the_National_Gallery_of_Victoria", 180, "AU", "National Gallery of Victoria", ["painting"], []),
        ("Paintings_in_the_National_Gallery_of_Australia", 150, "AU", "National Gallery of Australia", ["painting"], []),
        ("Paintings_in_the_Art_Gallery_of_South_Australia", 120, "AU", "Art Gallery of South Australia", ["painting"], []),
        ("Paintings_in_the_Queensland_Art_Gallery", 80, "AU", "Queensland Art Gallery", ["painting"], []),
        ("Paintings_in_the_Tasmanian_Museum_and_Art_Gallery", 80, "AU", "Tasmanian Museum and Art Gallery", ["painting"], []),
        # Key pre-1950 Australian landscape, harbour & colonial artists (PD in Australia & US)
        ("Paintings_by_Arthur_Streeton", 120, "AU", "Australian Public Domain Collection (Wikimedia Commons)", ["painting"], ["landscape"]),
        ("Paintings_by_Tom_Roberts", 90, "AU", "Australian Public Domain Collection (Wikimedia Commons)", ["painting"], []),
        ("Paintings_by_Frederick_McCubbin", 80, "AU", "Australian Public Domain Collection (Wikimedia Commons)", ["painting"], ["landscape"]),
        ("Paintings_by_Conrad_Martens", 100, "AU", "Australian Public Domain Collection (Wikimedia Commons)", ["painting"], ["landscape", "harbour"]),
        ("Paintings_by_John_Glover", 90, "AU", "Australian Public Domain Collection (Wikimedia Commons)", ["painting"], ["landscape"]),
        ("Paintings_by_Eugene_von_Guerard", 90, "AU", "Australian Public Domain Collection (Wikimedia Commons)", ["painting"], ["landscape"]),
        ("Paintings_by_Charles_Conder", 70, "AU", "Australian Public Domain Collection (Wikimedia Commons)", ["painting"], []),
        ("Paintings_by_S._T._Gill", 90, "AU", "Australian Public Domain Collection (Wikimedia Commons)", ["painting"], ["town", "historical-scene"]),
        ("Paintings_by_Clarice_Beckett", 70, "AU", "Australian Public Domain Collection (Wikimedia Commons)", ["painting"], ["landscape", "city"]),
        ("Paintings_by_Elioth_Gruner", 60, "AU", "Australian Public Domain Collection (Wikimedia Commons)", ["painting"], ["landscape"]),
        ("Paintings_by_Walter_Withers", 60, "AU", "Australian Public Domain Collection (Wikimedia Commons)", ["painting"], ["landscape"]),
        ("Paintings_by_William_Charles_Piguenit", 60, "AU", "Australian Public Domain Collection (Wikimedia Commons)", ["painting"], ["landscape"]),
        ("Paintings_by_John_Skinner_Prout", 60, "AU", "Australian Public Domain Collection (Wikimedia Commons)", ["painting"], ["landscape", "town"]),
        ("Paintings_by_Oswald_Brierly", 50, "AU", "Australian Public Domain Collection (Wikimedia Commons)", ["painting"], ["maritime", "vessel"]),
        ("Paintings_by_Frederick_Garling", 50, "AU", "Australian Public Domain Collection (Wikimedia Commons)", ["painting"], ["maritime", "vessel", "harbour"]),
    ]

    by_id: dict[str, dict] = {}
    for cat, limit, country, attrib, wts, subs in sources:
        batch = fetch_commons_category(cat, limit, country, attrib, wts, subs, max_year=1955)
        added = 0
        for rec in batch:
            if rec["id"] not in by_id:
                by_id[rec["id"]] = rec
                added += 1
        if added:
            print(f"  cat:{cat}: +{added} (total {len(by_id)})")

    search_sources = [
        ('"State Library of New South Wales" (painting OR watercolour OR watercolor OR harbour OR sydney)', "State Library of New South Wales", 220, "AU", "State Library of New South Wales", [], []),
        ('"State Library of Victoria" (painting OR watercolour OR melbourne OR victoria)', "State Library of Victoria", 180, "AU", "State Library of Victoria", [], []),
        ('"National Library of Australia" (painting OR watercolour OR watercolor OR ship OR harbour OR town)', "National Library of Australia", 220, "AU", "National Library of Australia", [], []),
        ('"State Library of Queensland" (harbour OR river OR ship OR town OR bridge OR brisbane)', "State Library of Queensland", 120, "AU", "State Library of Queensland", [], []),
        ('"State Library of South Australia" (adelaide OR watercolour OR ship OR harbour OR street)', "State Library of South Australia", 120, "AU", "State Library of South Australia", [], []),
        ('"State Library of Western Australia" (perth OR fremantle OR ship OR harbour OR town)', "State Library of Western Australia", 80, "AU", "State Library of Western Australia", [], []),
        ('"Libraries Tasmania" (hobart OR launceston OR watercolour OR painting OR harbour)', "Libraries Tasmania", 80, "AU", "Libraries Tasmania", [], []),
        ('"Art Gallery of New South Wales" painting', "Art Gallery of New South Wales", 200, "AU", "Art Gallery of New South Wales", ["painting"], []),
        ('"National Gallery of Victoria" painting', "National Gallery of Victoria", 200, "AU", "National Gallery of Victoria", ["painting"], []),
        ('"National Gallery of Australia" painting', "National Gallery of Australia", 160, "AU", "National Gallery of Australia", ["painting"], []),
        ('"Art Gallery of South Australia" painting', "Art Gallery of South Australia", 120, "AU", "Art Gallery of South Australia", ["painting"], []),
        ('"Arthur Streeton" painting', "Arthur Streeton", 100, "AU", "Australian Public Domain Collection (Wikimedia Commons)", ["painting"], ["landscape"]),
        ('"Conrad Martens" (watercolour OR painting OR sydney OR harbour)', "Conrad Martens", 100, "AU", "Australian Public Domain Collection (Wikimedia Commons)", ["painting"], ["landscape", "harbour"]),
        ('"John Glover" australia painting', "John Glover", 80, "AU", "Australian Public Domain Collection (Wikimedia Commons)", ["painting"], ["landscape"]),
        ('"Tom Roberts" painting', "Tom Roberts", 80, "AU", "Australian Public Domain Collection (Wikimedia Commons)", ["painting"], []),
        ('"Frederick McCubbin" painting', "Frederick McCubbin", 70, "AU", "Australian Public Domain Collection (Wikimedia Commons)", ["painting"], ["landscape"]),
        ('"Eugene von Guerard" painting', "Eugene von Guerard", 70, "AU", "Australian Public Domain Collection (Wikimedia Commons)", ["painting"], ["landscape"]),
        ('"S. T. Gill" (watercolour OR adelaide OR melbourne OR goldfields)', "S. T. Gill", 80, "AU", "Australian Public Domain Collection (Wikimedia Commons)", ["painting"], ["town", "historical-scene"]),
        ('"Oswald Brierly" (ship OR harbour OR sydney OR painting)', "Oswald Brierly", 50, "AU", "Australian Public Domain Collection (Wikimedia Commons)", ["painting"], ["maritime", "vessel"]),
    ]
    for query, label, limit, country, attrib, wts, subs in search_sources:
        batch = fetch_commons_search(query, label, limit, country, attrib, wts, subs, max_year=1955)
        added = 0
        for rec in batch:
            if rec["id"] not in by_id:
                by_id[rec["id"]] = rec
                added += 1
        print(f"  search:{label}: +{added} (total {len(by_id)})")

    return {
        "version": "1",
        "id": "aus-heritage",
        "displayName": "Australian Libraries & Galleries",
        "allowedHosts": ["upload.wikimedia.org", "content.ngv.vic.gov.au"],
        "limitations": ["offline-indexed public-domain catalog from Australian state libraries, NLA, and state/national galleries via Wikimedia Commons"],
        "records": sorted(by_id.values(), key=lambda r: r["id"]),
    }


def build_wikimedia_classics_pack() -> dict:
    print("Harvesting Classic Museum Collections pack (wikimedia-classics)...")
    sources = [
        # British & Maritime Museums (no easy public search API)
        ("Paintings_in_the_National_Maritime_Museum,_London", 220, "GB", "Royal Museums Greenwich (National Maritime Museum)", ["painting"], ["maritime", "vessel"]),
        ("Paintings_in_the_Yale_Center_for_British_Art", 220, "GB", "Yale Center for British Art", ["painting"], []),
        ("Paintings_in_the_National_Gallery,_London", 220, "GB", "The National Gallery, London", ["painting"], []),
        ("Paintings_by_J._M._W._Turner", 140, "GB", "British Public Domain Collection (Wikimedia Commons)", ["painting"], ["landscape", "maritime"]),
        ("Paintings_by_John_Constable", 110, "GB", "British Public Domain Collection (Wikimedia Commons)", ["painting"], ["landscape"]),
        ("Paintings_by_John_Atkinson_Grimshaw", 90, "GB", "British Public Domain Collection (Wikimedia Commons)", ["painting"], ["city", "harbour"]),
        ("Paintings_by_Samuel_Scott", 60, "GB", "British Public Domain Collection (Wikimedia Commons)", ["painting"], ["city", "maritime", "vessel"]),
        ("Paintings_by_Thomas_Luny", 60, "GB", "British Public Domain Collection (Wikimedia Commons)", ["painting"], ["maritime", "vessel"]),
        # Dutch Golden Age & Rijksmuseum (diverse genres)
        ("Marine_paintings_in_the_Rijksmuseum", 180, "NL", "Rijksmuseum, Amsterdam", ["painting"], ["maritime", "vessel"]),
        ("Landscape_paintings_in_the_Rijksmuseum", 180, "NL", "Rijksmuseum, Amsterdam", ["painting"], ["landscape"]),
        ("Cityscapes_in_the_Rijksmuseum", 140, "NL", "Rijksmuseum, Amsterdam", ["painting"], ["city", "architecture"]),
        ("Still-life_paintings_in_the_Rijksmuseum", 100, "NL", "Rijksmuseum, Amsterdam", ["painting"], ["still-life"]),
        ("Portrait_paintings_in_the_Rijksmuseum", 100, "NL", "Rijksmuseum, Amsterdam", ["painting"], ["portrait"]),
        # Classic European Cities, Seascapes & Landscapes
        ("Paintings_by_Canaletto", 120, "IT", "European Public Domain Collection (Wikimedia Commons)", ["painting"], ["city", "architecture"]),
        ("Paintings_by_Bernardo_Bellotto", 80, "IT", "European Public Domain Collection (Wikimedia Commons)", ["painting"], ["city", "architecture"]),
        ("Paintings_by_Ivan_Aivazovsky", 140, "RU", "European Public Domain Collection (Wikimedia Commons)", ["painting"], ["maritime", "vessel"]),
        ("Paintings_by_Willem_van_de_Velde_(II)", 100, "NL", "Dutch Public Domain Collection (Wikimedia Commons)", ["painting"], ["maritime", "vessel"]),
        ("Paintings_by_Jacob_van_Ruisdael", 100, "NL", "Dutch Public Domain Collection (Wikimedia Commons)", ["painting"], ["landscape"]),
        ("Paintings_by_Eugène_Boudin", 120, "FR", "French Public Domain Collection (Wikimedia Commons)", ["painting"], ["harbour", "maritime", "vessel"]),
        ("Paintings_by_Camille_Pissarro", 120, "FR", "French Public Domain Collection (Wikimedia Commons)", ["painting"], ["landscape", "city"]),
        ("Paintings_by_Claude_Monet", 120, "FR", "French Public Domain Collection (Wikimedia Commons)", ["painting"], ["landscape"]),
        ("Paintings_by_Alfred_Sisley", 100, "FR", "French Public Domain Collection (Wikimedia Commons)", ["painting"], ["landscape", "village"]),
        ("Paintings_by_Caspar_David_Friedrich", 80, "DE", "German Public Domain Collection (Wikimedia Commons)", ["painting"], ["landscape"]),
        ("Paintings_by_Joaquín_Sorolla", 80, "ES", "Spanish Public Domain Collection (Wikimedia Commons)", ["painting"], ["coast", "maritime"]),
        # American Landscapes, Cities & Maritime
        ("Hudson_River_School_paintings", 150, "US", "American Public Domain Collection (Wikimedia Commons)", ["painting"], ["landscape"]),
        ("Paintings_by_Albert_Bierstadt", 110, "US", "American Public Domain Collection (Wikimedia Commons)", ["painting"], ["landscape", "mountain"]),
        ("Paintings_by_Frederic_Edwin_Church", 90, "US", "American Public Domain Collection (Wikimedia Commons)", ["painting"], ["landscape"]),
        ("Paintings_by_Winslow_Homer", 110, "US", "American Public Domain Collection (Wikimedia Commons)", ["painting"], ["maritime", "coast"]),
        ("Paintings_by_Fitz_Henry_Lane", 90, "US", "American Public Domain Collection (Wikimedia Commons)", ["painting"], ["maritime", "vessel", "harbour"]),
        ("Paintings_by_Childe_Hassam", 100, "US", "American Public Domain Collection (Wikimedia Commons)", ["painting"], ["city", "coast"]),
        ("Paintings_in_the_Smithsonian_American_Art_Museum", 140, "US", "Smithsonian American Art Museum", ["painting"], []),
    ]

    by_id: dict[str, dict] = {}
    for cat, limit, country, attrib, wts, subs in sources:
        batch = fetch_commons_category(cat, limit, country, attrib, wts, subs, max_year=1950)
        added = 0
        for rec in batch:
            if rec["id"] not in by_id:
                by_id[rec["id"]] = rec
                added += 1
        if added:
            print(f"  cat:{cat}: +{added} (total {len(by_id)})")

    search_sources = [
        ('"National Maritime Museum" painting (ship OR harbour OR sea OR battle OR port)', "National Maritime Museum", 220, "GB", "Royal Museums Greenwich (National Maritime Museum)", ["painting"], ["maritime", "vessel"]),
        ('"Yale Center for British Art" painting (landscape OR coast OR town OR london OR ship OR harbour)', "Yale Center for British Art", 220, "GB", "Yale Center for British Art", ["painting"], []),
        ('"National Gallery, London" painting', "National Gallery, London", 200, "GB", "The National Gallery, London", ["painting"], []),
        ('"Rijksmuseum" painting (ship OR harbour OR marine OR sea)', "Rijksmuseum Maritime", 180, "NL", "Rijksmuseum, Amsterdam", ["painting"], ["maritime", "vessel"]),
        ('"Rijksmuseum" painting (landscape OR city OR canal OR windmill OR town)', "Rijksmuseum Landscapes & Cities", 200, "NL", "Rijksmuseum, Amsterdam", ["painting"], ["landscape"]),
        ('"Rijksmuseum" painting (still life OR portrait)', "Rijksmuseum Portraits & Still Life", 140, "NL", "Rijksmuseum, Amsterdam", ["painting"], []),
        ('"Joseph Mallord William Turner" painting', "J.M.W. Turner", 160, "GB", "British Public Domain Collection (Wikimedia Commons)", ["painting"], ["landscape", "maritime"]),
        ('"John Constable" painting', "John Constable", 100, "GB", "British Public Domain Collection (Wikimedia Commons)", ["painting"], ["landscape"]),
        ('"John Atkinson Grimshaw" painting', "John Atkinson Grimshaw", 80, "GB", "British Public Domain Collection (Wikimedia Commons)", ["painting"], ["city", "harbour"]),
        ('"Canaletto" painting (venice OR london OR canal OR piazza)', "Canaletto", 140, "IT", "European Public Domain Collection (Wikimedia Commons)", ["painting"], ["city", "architecture"]),
        ('"Willem van de Velde" painting ship', "Willem van de Velde", 120, "NL", "Dutch Public Domain Collection (Wikimedia Commons)", ["painting"], ["maritime", "vessel"]),
        ('"Ivan Aivazovsky" painting', "Ivan Aivazovsky", 140, "RU", "European Public Domain Collection (Wikimedia Commons)", ["painting"], ["maritime", "vessel"]),
        ('"Eugène Boudin" painting', "Eugène Boudin", 120, "FR", "French Public Domain Collection (Wikimedia Commons)", ["painting"], ["harbour", "maritime", "vessel"]),
        ('"Camille Pissarro" painting', "Camille Pissarro", 120, "FR", "French Public Domain Collection (Wikimedia Commons)", ["painting"], ["landscape", "city"]),
        ('"Claude Monet" painting', "Claude Monet", 120, "FR", "French Public Domain Collection (Wikimedia Commons)", ["painting"], ["landscape"]),
        ('"Alfred Sisley" painting', "Alfred Sisley", 90, "FR", "French Public Domain Collection (Wikimedia Commons)", ["painting"], ["landscape"]),
        ('"Albert Bierstadt" painting', "Albert Bierstadt", 120, "US", "American Public Domain Collection (Wikimedia Commons)", ["painting"], ["landscape", "mountain"]),
        ('"Frederic Edwin Church" painting', "Frederic Edwin Church", 90, "US", "American Public Domain Collection (Wikimedia Commons)", ["painting"], ["landscape"]),
        ('"Fitz Henry Lane" painting', "Fitz Henry Lane", 90, "US", "American Public Domain Collection (Wikimedia Commons)", ["painting"], ["maritime", "vessel", "harbour"]),
        ('"Winslow Homer" painting', "Winslow Homer", 100, "US", "American Public Domain Collection (Wikimedia Commons)", ["painting"], ["maritime", "coast"]),
        ('"Childe Hassam" painting', "Childe Hassam", 90, "US", "American Public Domain Collection (Wikimedia Commons)", ["painting"], ["city", "coast"]),
        ('"Smithsonian American Art Museum" painting', "Smithsonian American Art Museum", 150, "US", "Smithsonian American Art Museum", ["painting"], []),
    ]
    for query, label, limit, country, attrib, wts, subs in search_sources:
        batch = fetch_commons_search(query, label, limit, country, attrib, wts, subs, max_year=1950)
        added = 0
        for rec in batch:
            if rec["id"] not in by_id:
                by_id[rec["id"]] = rec
                added += 1
        print(f"  search:{label}: +{added} (total {len(by_id)})")

    return {
        "version": "1",
        "id": "wikimedia-classics",
        "displayName": "Classic Museums (Wikimedia Commons)",
        "allowedHosts": ["upload.wikimedia.org"],
        "limitations": ["offline-indexed public-domain catalog covering National Gallery London, Royal Museums Greenwich, Yale Center for British Art, Rijksmuseum, Smithsonian, and classic European/American collections"],
        "records": sorted(by_id.values(), key=lambda r: r["id"]),
    }


def build_nga_pack(max_records: int = 4500) -> dict:
    print("Harvesting National Gallery of Art (Washington, DC) CC0 Open Data...")
    objects_csv = http_get_text(f"{NGA_BASE}/objects.csv")
    images_csv = http_get_text(f"{NGA_BASE}/published_images.csv")
    terms_csv = http_get_text(f"{NGA_BASE}/objects_terms.csv")

    # Map objectid -> primary published IIIF image
    images_by_obj: dict[str, dict] = {}
    for row in csv.DictReader(io.StringIO(images_csv)):
        obj_id = (row.get("depictstmsobjectid") or "").strip()
        iiif = (row.get("iiifurl") or "").strip()
        if not obj_id or not iiif.startswith("https://api.nga.gov/iiif/"):
            continue
        view_type = (row.get("viewtype") or "").strip().lower()
        if obj_id in images_by_obj and view_type != "primary":
            continue
        w = int(row.get("width") or 0)
        h = int(row.get("height") or 0)
        if max(w, h) < 800 or min(w, h) < 400:
            continue
        images_by_obj[obj_id] = {"iiif": iiif, "w": w, "h": h}

    # Map objectid -> terms (subjects/styles/themes)
    terms_by_obj: dict[str, list[str]] = {}
    for row in csv.DictReader(io.StringIO(terms_csv)):
        obj_id = (row.get("objectid") or "").strip()
        term = (row.get("term") or "").strip()
        ttype = (row.get("termtype") or "").strip().lower()
        if obj_id and term and ttype in ("subject", "theme", "style", "school", "technique"):
            terms_by_obj.setdefault(obj_id, []).append(term)

    records: list[dict] = []
    # Prioritize paintings first, then watercolours/drawings/prints/photographs so
    # all genres & work types are richly represented within max_records.
    buckets: dict[str, list[dict]] = {"painting": [], "drawing": [], "print": [], "photograph": [], "other": []}

    for row in csv.DictReader(io.StringIO(objects_csv)):
        obj_id = (row.get("objectid") or "").strip()
        img = images_by_obj.get(obj_id)
        if not img:
            continue
        classification = (row.get("classification") or "").strip()
        medium = (row.get("medium") or "").strip()
        title = (row.get("title") or "").strip()
        if not title:
            continue
        cl_lower = f"{classification} {medium}".lower()
        if "painting" in cl_lower or "watercolour" in cl_lower or "watercolor" in cl_lower or "oil on" in cl_lower:
            bucket = "painting"
            work_types = ["painting"]
        elif "drawing" in cl_lower or "pastel" in cl_lower:
            bucket = "drawing"
            work_types = ["drawing"]
        elif "photograph" in cl_lower:
            bucket = "photograph"
            work_types = ["photograph"]
        elif "print" in cl_lower or "etching" in cl_lower or "engraving" in cl_lower or "lithograph" in cl_lower:
            bucket = "print"
            work_types = ["print"]
        else:
            bucket = "other"
            work_types = [classification or "other"]

        begin_year = None
        end_year = None
        try:
            if row.get("beginyear"):
                begin_year = int(float(row["beginyear"]))
            if row.get("endyear"):
                end_year = int(float(row["endyear"]))
        except ValueError:
            pass
        date_display = (row.get("displaydate") or "").strip()
        if begin_year is None:
            begin_year, end_year = parse_year_range(date_display)
        if end_year is None:
            end_year = begin_year

        artist = (row.get("attribution") or "").strip()
        credit = (row.get("creditline") or "").strip()
        raw_terms = terms_by_obj.get(obj_id, [])
        subjects = infer_subjects(f"{title} {' '.join(raw_terms)}")
        countries = []
        school_text = " ".join(raw_terms).lower()
        for label, code in [
            ("american", "US"), ("british", "GB"), ("english", "GB"), ("french", "FR"),
            ("dutch", "NL"), ("flemish", "BE"), ("italian", "IT"), ("german", "DE"),
            ("spanish", "ES"), ("danish", "DK"), ("australian", "AU"), ("swiss", "CH"),
            ("austrian", "AT"), ("russian", "RU"), ("japanese", "JP"), ("chinese", "CN"),
        ]:
            if label in school_text:
                countries.append(code)

        rec = {
            "id": obj_id,
            "title": title[:200],
            "artist": artist[:120],
            "artistCountries": sorted(set(countries)),
            "dateDisplay": date_display[:60],
            "yearEarliest": begin_year,
            "yearLatest": end_year,
            "workTypes": work_types,
            "media": [medium[:120]] if medium else [],
            "subjects": subjects,
            "tags": sorted(set(raw_terms))[:15],
            "publicDomain": True,
            "rightsLabel": "CC0",
            "rightsUrl": "https://creativecommons.org/publicdomain/zero/1.0/",
            "sourceUrl": f"https://www.nga.gov/collection/art-object-page.{obj_id}.html",
            "attribution": f"National Gallery of Art, Washington; {credit}" if credit else "National Gallery of Art, Washington",
            "imageUrl": img["iiif"],
            "imageKind": "iiif",
            "width": img["w"],
            "height": img["h"],
        }
        buckets[bucket].append(rec)

    # Take all paintings (up to 3000) plus balanced drawings, prints, photographs
    # so NGA stays rich across all tastes while keeping the embedded pack compact.
    quotas = {"painting": 3000, "drawing": 700, "print": 500, "photograph": 300}
    for bucket, quota in quotas.items():
        # Prefer records with richer subject tags first
        items = sorted(buckets[bucket], key=lambda r: (-len(r["subjects"]), r["id"]))
        records.extend(items[:quota])
        print(f"  NGA {bucket}: kept {min(len(items), quota)} of {len(items)}")

    records = records[:max_records]
    return {
        "version": "1",
        "id": "nga",
        "displayName": "National Gallery of Art, Washington",
        "allowedHosts": ["api.nga.gov"],
        "limitations": ["offline-indexed from the National Gallery of Art CC0 Open Data release with IIIF image delivery"],
        "records": sorted(records, key=lambda r: r["id"]),
    }


def write_pack(pack: dict, filename: str) -> None:
    PACKS_DIR.mkdir(parents=True, exist_ok=True)
    path = PACKS_DIR / filename
    raw = json.dumps(pack, ensure_ascii=False, separators=(",", ":")).encode("utf-8")
    with gzip.open(path, "wb", compresslevel=9) as gz:
        gz.write(raw)
    size_kb = path.stat().st_size / 1024.0
    print(f"Wrote {path.relative_to(ROOT)}: {len(pack['records'])} records ({size_kb:.1f} KiB gzipped)")


def main() -> None:
    targets = set(sys.argv[1:]) or {"aus-heritage", "nga", "wikimedia-classics"}
    if "aus-heritage" in targets:
        write_pack(build_aus_heritage_pack(), "aus-heritage.json.gz")
    if "nga" in targets:
        write_pack(build_nga_pack(), "nga.json.gz")
    if "wikimedia-classics" in targets:
        write_pack(build_wikimedia_classics_pack(), "wikimedia-classics.json.gz")


if __name__ == "__main__":
    main()
