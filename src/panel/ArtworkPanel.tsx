/* eslint-disable react-hooks/exhaustive-deps */
import React, { useEffect, useMemo, useRef, useState } from 'react';
import type { PanelProps } from '@grafana/data';
import { Alert, LoadingPlaceholder, useTheme2 } from '@grafana/ui';
import { artworkPresentation } from './presentation';
import { resourceClient } from './api';
import { durationSeconds, migrateOptions } from './options';
import { filterFingerprint } from './fingerprint';
import { dashboardUidFromLocation, rotationKey, rotationStorage } from './storage';
import { AbsoluteDeadlineTimer } from './timer';
import { newRotationState, nextUnseen } from './shuffle';
import type { Artwork, ArtworkPanelOptions, CatalogResponse, ProviderHealth, RotationState } from './types';

interface ArtworkPanelProps extends PanelProps<ArtworkPanelOptions> {}
type LoadStatus = 'loading' | 'ready' | 'empty' | 'error';

function candidateParts(key: string): { provider: string; id: string } {
  const colon = key.indexOf(':');
  if (colon > 0) {return { provider: key.slice(0, colon), id: key.slice(colon + 1) };}
  const slash = key.indexOf('/');
  if (slash > 0) {return { provider: key.slice(0, slash), id: key.slice(slash + 1) };}
  return { provider: '', id: key };
}

function preloadImage(url: string): Promise<void> {
  return new Promise((resolve, reject) => {
    const image = new Image();
    image.onload = () => {
      const decoded = image.decode?.();
      if (decoded) {decoded.then(() => resolve()).catch(reject);}
      else {resolve();}
    };
    image.onerror = () => reject(new Error('Artwork image could not be loaded'));
    image.src = url;
  });
}

function imageSize(width: number, height: number): { width: number; height: number } {
  const dpr = Math.min(globalThis.devicePixelRatio || 1, 2);
  return { width: Math.max(1, Math.round(width * dpr)), height: Math.max(1, Math.round(height * dpr)) };
}
const PROVIDER_NAMES: Record<string, string> = {
  cleveland: 'Cleveland Museum of Art',
  smk: 'SMK — National Gallery of Denmark',
  artic: 'Art Institute of Chicago',
  met: 'The Metropolitan Museum of Art',
  vam: 'Victoria and Albert Museum',
};


export function ArtworkPanel({ options: rawOptions, width, height, id, title }: ArtworkPanelProps) {
  const options = useMemo(() => migrateOptions(rawOptions), [rawOptions]);
  const theme = useTheme2();
  const [status, setStatus] = useState<LoadStatus>('loading');
  const [message, setMessage] = useState('');
  const [catalog, setCatalog] = useState<CatalogResponse>();
  const [eligibleCount, setEligibleCount] = useState(0);
  const [warnings, setWarnings] = useState<string[]>([]);
  const [current, setCurrent] = useState<Artwork>();
  const [currentImage, setCurrentImage] = useState('');
  const [health, setHealth] = useState<ProviderHealth[]>([]);
  const [hovered, setHovered] = useState(false);
  const fingerprintRef = useRef('');
  const rotationRef = useRef<RotationState>();
  const timerRef = useRef(new AbsoluteDeadlineTimer());
  const cancelledRef = useRef(false);
  const pausedDeadlineRef = useRef<number>();
  const dimensionsRef = useRef({ width, height });
  dimensionsRef.current = { width, height };
  const prefetchedRef = useRef<{ key: string; artwork: Artwork; imageUrl: string }>();
  const requestRevision = useRef(0);

  useEffect(() => {
    let cancelled = false;
    cancelledRef.current = false;
    const revision = ++requestRevision.current;
    setStatus('loading');
    setMessage('');
    setCurrent(undefined);
    setEligibleCount(0);
    setWarnings([]);
    setCurrentImage('');
    timerRef.current.stop();

    async function loadCatalog(): Promise<void> {
      try {
        const fingerprint = await filterFingerprint(options);
        if (cancelled || revision !== requestRevision.current) {return;}
        fingerprintRef.current = fingerprint;
        const [nextCatalog, preview, healthResponse] = await Promise.all([
          resourceClient.createCatalog(options),
          resourceClient.preview(options).catch(() => undefined),
          resourceClient.health().catch(() => undefined),
        ]);
        if (cancelled || revision !== requestRevision.current) {return;}
        setCatalog(nextCatalog);
        setHealth(healthResponse?.providers ?? []);
        setEligibleCount(preview?.count ?? nextCatalog.count);
        setWarnings([...(preview?.warnings ?? []), ...(nextCatalog.warnings ?? [])]);
        if (!nextCatalog.keys?.length) {
          setStatus('empty');
          setMessage(nextCatalog.warnings?.join(' ') || 'No artworks match the current filters.');
          return;
        }
        const key = rotationKey(dashboardUidFromLocation(), id, fingerprint);
        const saved = await rotationStorage.load(key);
        if (cancelled || revision !== requestRevision.current) {return;}
        const now = Date.now();
        const savedUsable = saved && saved.catalogSnapshot === nextCatalog.snapshot && saved.filterFingerprint === fingerprint && saved.queue.length > 0;
        const rotation = savedUsable ? saved : newRotationState(fingerprint, nextCatalog.snapshot, nextCatalog.keys, options.weightMode, options.providerWeights, now);
        rotationRef.current = rotation;
        await showNext(rotation, nextCatalog, savedUsable && rotation.lastDisplayed && rotation.nextChangeAt > now ? rotation.lastDisplayed : undefined, cancelled);
        if (cancelled || revision !== requestRevision.current) {return;}
        await rotationStorage.save(key, rotation);
      } catch (error) {
        if (!cancelled && revision === requestRevision.current) {
          setStatus('error');
          setMessage((error as { message?: string }).message ?? 'Artwork service is unavailable.');
        }
      }
    }

    async function showNext(rotation: RotationState, nextCatalog: CatalogResponse, preferredKey: string | undefined, isCancelled: boolean): Promise<void> {
      let key = preferredKey;
      if (!key) {key = nextUnseen(rotation);}
      while (key && !isCancelled && !cancelledRef.current) {
        try {
          const { provider, id: providerId } = candidateParts(key);
          const artwork = nextCatalog.artworks?.find((item) => item.key === key) ?? await resourceClient.artwork(nextCatalog.snapshot, provider, providerId);
          const dimensions = imageSize(dimensionsRef.current.width, dimensionsRef.current.height);
          const imageUrl = resourceClient.imageUrl(provider, providerId, options.fit, dimensions.width, dimensions.height);
          await preloadImage(imageUrl);
          if (isCancelled || cancelledRef.current) {return;}
          setCurrent(artwork);
          setCurrentImage(imageUrl);
          rotation.nextChangeAt = preferredKey && rotation.nextChangeAt > Date.now() ? rotation.nextChangeAt : Date.now() + durationSeconds(options) * 1000;
          setStatus('ready');
          rotation.lastDisplayed = key;
          timerRef.current.start(rotation.nextChangeAt, () => {
            void advance(rotation, nextCatalog);
          });
          void prefetchNext(rotation, nextCatalog);
          return;
        } catch {
          if (!rotation.quarantined.includes(key)) {rotation.quarantined.push(key);}
          key = nextUnseen(rotation);
        }
      }
      if (!current) {
        setStatus('error');
        setMessage('The matching artworks could not be loaded. Try another provider or filter.');
      }
    }

    void loadCatalog();
    return () => {
      cancelled = true;
      cancelledRef.current = true;
      prefetchedRef.current = undefined;
      timerRef.current.stop();
    };
  }, [id, options]);

  useEffect(() => {
    if (!current) {return;}
    const { provider, id: providerId } = candidateParts(current.key);
    const dimensions = imageSize(width, height);
    const imageUrl = resourceClient.imageUrl(provider, providerId, options.fit, dimensions.width, dimensions.height);
    let active = true;
    preloadImage(imageUrl).then(() => {
      if (active) {setCurrentImage(imageUrl);}
    }).catch(() => {
      // Keep the decoded image from the previous panel size when a resize request fails.
    });
    return () => {
      active = false;
    };
  }, [width, height, current?.key, options.fit]);

  useEffect(() => {
    const timer = timerRef.current;
    if (status !== 'ready') {return;}
    const deadline = timer.getDeadline();
    if (deadline !== undefined) {timer.start(Date.now() + durationSeconds(options) * 1000, () => {
      const rotation = rotationRef.current;
      if (rotation && catalog) {void advance(rotation, catalog);}
    });}
    return () => timer.stop();
  }, [options.duration, options.durationUnit]);

  useEffect(() => {
    const onVisibility = () => {
      if (document.visibilityState === 'visible') {timerRef.current.resume();}
    };
    document.addEventListener('visibilitychange', onVisibility);
    return () => document.removeEventListener('visibilitychange', onVisibility);
  }, []);

  async function prefetchNext(rotation: RotationState, nextCatalog: CatalogResponse): Promise<void> {
    const key = rotation.queue.slice(rotation.cursor).find((candidate) => !rotation.quarantined.includes(candidate));
    if (!key || prefetchedRef.current?.key === key) {return;}
    try {
      const { provider, id: providerId } = candidateParts(key);
      const artwork = nextCatalog.artworks?.find((item) => item.key === key) ?? await resourceClient.artwork(nextCatalog.snapshot, provider, providerId);
      const dimensions = imageSize(dimensionsRef.current.width, dimensionsRef.current.height);
      const imageUrl = resourceClient.imageUrl(provider, providerId, options.fit, dimensions.width, dimensions.height);
      await preloadImage(imageUrl);
      if (!cancelledRef.current) {prefetchedRef.current = { key, artwork, imageUrl };}
    } catch {
      // The normal advance path quarantines this key and tries another record.
    }
  }

  async function advance(rotation: RotationState, nextCatalog: CatalogResponse): Promise<void> {
    const key = nextUnseen(rotation);
    if (!key) {
      const replacement = newRotationState(fingerprintRef.current, nextCatalog.snapshot, nextCatalog.keys ?? [], options.weightMode, options.providerWeights, Date.now(), rotation.lastDisplayed);
      rotationRef.current = replacement;
      const firstKey = nextUnseen(replacement);
      if (firstKey) {await showReplacement(replacement, nextCatalog, firstKey);}
      return;
    }
    await showReplacement(rotation, nextCatalog, key);
  }

  async function showReplacement(rotation: RotationState, nextCatalog: CatalogResponse, key = rotation.lastDisplayed): Promise<void> {
    if (!key) {return;}
    try {
      const prepared = prefetchedRef.current?.key === key ? prefetchedRef.current : undefined;
      prefetchedRef.current = undefined;
      let artwork: Artwork;
      let imageUrl: string;
      if (prepared) {
        artwork = prepared.artwork;
        imageUrl = prepared.imageUrl;
      } else {
        const { provider, id: providerId } = candidateParts(key);
        artwork = nextCatalog.artworks?.find((item) => item.key === key) ?? await resourceClient.artwork(nextCatalog.snapshot, provider, providerId);
        const dimensions = imageSize(dimensionsRef.current.width, dimensionsRef.current.height);
        imageUrl = resourceClient.imageUrl(provider, providerId, options.fit, dimensions.width, dimensions.height);
        await preloadImage(imageUrl);
      }
      setCurrent(artwork);
      setCurrentImage(imageUrl);
      rotation.lastDisplayed = key;
      rotation.nextChangeAt = Date.now() + durationSeconds(options) * 1000;
      timerRef.current.start(rotation.nextChangeAt, () => void advance(rotation, nextCatalog));
      void prefetchNext(rotation, nextCatalog);
      await rotationStorage.save(rotationKey(dashboardUidFromLocation(), id, fingerprintRef.current), rotation);
    } catch {
      if (!rotation.quarantined.includes(key)) {rotation.quarantined.push(key);}
      await advance(rotation, nextCatalog);
    }
  }

  const foreground = options.contrast === 'light' ? '#fff' : options.contrast === 'dark' ? '#111' : theme.colors.text.primary;
  const background = options.backgroundFill ? options.backgroundColor : 'transparent';
  const metadata = [
    options.showTitle && current?.title ? <div key="title" style={{ fontWeight: 600 }}>{current.title}</div> : null,
    options.showArtist && current?.artist ? <div key="artist">{current.artist}</div> : null,
    options.showDate && current?.dateDisplay ? <div key="date">{current.dateDisplay}</div> : null,
    options.showMuseum && current?.provider ? <div key="museum">{PROVIDER_NAMES[current.provider] ?? current.provider}</div> : null,
    options.showAttribution && current?.attribution ? <small key="attribution">{current.attribution}</small> : null,
  ].filter(Boolean);

  if (status === 'loading') {return <LoadingPlaceholder text="Loading artwork catalog…" />;}
  if (status === 'empty') {return <Alert severity="info" title="No matching artwork">{message}</Alert>;}
  if (status === 'error') {return <Alert severity="error" title="Artwork unavailable">{message}</Alert>;}

  const presentation = current ? artworkPresentation(current, currentImage, options.altText) : { src: currentImage, alt: 'Artwork' };
  const metadataBlock = metadata.length > 0 ? <div style={{ padding: '12px 16px', background: options.metadataBackground ? 'color-mix(in srgb, #000 65%, transparent)' : 'transparent', color: '#fff', ...(options.metadataPlacement === 'overlay' ? { position: 'absolute', left: 0, right: 0, bottom: 0 } as const : {}) }}>{metadata}</div> : null;
  const image = <img
    src={presentation.src}
    alt={presentation.alt}
    title={options.tooltip ? current?.title : undefined}
    style={{ width: '100%', height: options.metadataPlacement === 'overlay' ? '100%' : 'auto', minHeight: 0, flex: options.metadataPlacement === 'overlay' ? undefined : '1 1 auto', objectFit: options.fit === 'natural' ? 'contain' : options.fit, display: 'block', transition: options.transition === 'crossfade' && !hovered ? 'opacity 400ms ease' : undefined }}
  />;
  const content = <div
    role="region"
    aria-label={title ? `${title} artwork` : 'Artwork'}
    aria-live="polite"
    onMouseEnter={() => {
      setHovered(true);
      if (options.pauseOnHover) {
        pausedDeadlineRef.current = timerRef.current.getDeadline();
        timerRef.current.stop();
      }
    }}
    onMouseLeave={() => {
      setHovered(false);
      if (options.pauseOnHover && pausedDeadlineRef.current) {
        timerRef.current.start(pausedDeadlineRef.current, () => {
          const rotation = rotationRef.current;
          if (rotation && catalog) {void advance(rotation, catalog);}
        });
      }
    }}
    style={{ position: 'relative', display: 'flex', flexDirection: 'column', width: '100%', height: '100%', overflow: 'hidden', background, color: foreground }}
  >
    {options.metadataPlacement === 'top' ? metadataBlock : null}
    {image}
    {options.metadataPlacement !== 'top' ? metadataBlock : null}
    <div aria-label={`${eligibleCount} eligible artworks`} title={warnings.join(' ')} style={{ position: 'absolute', top: 8, right: 8, maxWidth: '80%', padding: '3px 6px', fontSize: 11, background: 'color-mix(in srgb, #000 55%, transparent)', color: '#fff' }}>
      {eligibleCount} eligible {eligibleCount === 1 ? 'artwork' : 'artworks'}{health.length > 0 ? ` · ${health.filter((item) => item.status === 'healthy').length}/${health.length} providers healthy` : ''}
      {warnings.length > 0 ? <span aria-label="Provider warnings"> · Some metadata is best-effort</span> : null}
    </div>

  </div>;
  if (options.clickable && current?.sourceUrl) {
    return <a href={current.sourceUrl} target="_blank" rel="noreferrer" aria-label={`Open ${current.title} at ${current.provider}`}>{content}</a>;
  }
  return content;
}
