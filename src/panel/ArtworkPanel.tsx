/* eslint-disable react-hooks/exhaustive-deps */
import React, { useEffect, useMemo, useRef, useState } from 'react';
import type { PanelProps } from '@grafana/data';
import { Alert, LoadingPlaceholder, useTheme2 } from '@grafana/ui';
import { artworkPresentation } from './presentation';
import { resourceClient } from './api';
import { durationSeconds, migrateOptions, panelOrientation, PROVIDER_LABELS } from './options';
import { canonicalFilterJson, filterFingerprint } from './fingerprint';
import {
  dashboardUidFromLocation,
  loadBlockedKeys,
  rotationKey,
  rotationStorage,
  saveBlockedKeys,
} from './storage';
import { AbsoluteDeadlineTimer } from './timer';
import {
  blockKey,
  markDisplayed,
  nextUnseen,
  reconcileRotationState,
} from './shuffle';
import { advanceRotationCandidate, cappedNextChangeAt } from './rotation';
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

const controlButtonStyle: React.CSSProperties = {
  background: 'color-mix(in srgb, #000 68%, transparent)',
  color: '#fff',
  border: '1px solid rgba(255,255,255,0.22)',
  borderRadius: 4,
  padding: '3px 8px',
  fontSize: 11,
  lineHeight: 1.3,
  cursor: 'pointer',
};

export function ArtworkPanel({ options: rawOptions, width, height, id, title }: ArtworkPanelProps) {
  const options = useMemo(() => migrateOptions(rawOptions), [rawOptions]);
  const theme = useTheme2();
  const [status, setStatus] = useState<LoadStatus>('loading');
  const [message, setMessage] = useState('');
  const [eligibleCount, setEligibleCount] = useState(0);
  const [warnings, setWarnings] = useState<string[]>([]);
  const [current, setCurrent] = useState<Artwork>();
  const [currentImage, setCurrentImage] = useState('');
  const [health, setHealth] = useState<ProviderHealth[]>([]);
  const [hovered, setHovered] = useState(false);
  const [manualPaused, setManualPaused] = useState(false);

  const fingerprintRef = useRef('');
  const rotationRef = useRef<RotationState>();
  const catalogRef = useRef<CatalogResponse>();
  const optionsRef = useRef(options);
  optionsRef.current = options;
  const manualPausedRef = useRef(manualPaused);
  manualPausedRef.current = manualPaused;
  const timerRef = useRef(new AbsoluteDeadlineTimer());
  const cancelledRef = useRef(false);
  const pausedDeadlineRef = useRef<number>();
  const dimensionsRef = useRef({ width, height });
  dimensionsRef.current = { width, height };
  const prefetchedRef = useRef<{ snapshot: string; key: string; artwork: Artwork; imageUrl: string }>();
  const requestRevision = useRef(0);
  const advanceRevision = useRef(0);
  const lastDurationSecondsRef = useRef(durationSeconds(options));

  // Only re-key catalog loads when the effective filter or auto-orientation bucket
  // actually changes — dashboard refreshes and display-only tweaks must not reload.
  const orientationBucket = panelOrientation(width, height);
  const effectivePanelSize = useMemo(
    () => (orientationBucket === 'landscape' ? { width: 16, height: 9 } : orientationBucket === 'portrait' ? { width: 9, height: 16 } : { width: 10, height: 10 }),
    [orientationBucket]
  );
  const effectivePanelSizeRef = useRef(effectivePanelSize);
  effectivePanelSizeRef.current = effectivePanelSize;
  const filterKey = useMemo(() => canonicalFilterJson(options, effectivePanelSize), [options, effectivePanelSize]);

  function scheduleNextAdvance(deadline: number): void {
    timerRef.current.start(deadline, () => {
      const latestRotation = rotationRef.current;
      const latestCatalog = catalogRef.current;
      if (latestRotation && latestCatalog) {
        void advance(latestRotation, latestCatalog);
      }
    });
  }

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
        const activeOptions = optionsRef.current;
        const fingerprint = await filterFingerprint(activeOptions, effectivePanelSize);
        if (cancelled || revision !== requestRevision.current) {return;}
        fingerprintRef.current = fingerprint;
        const [nextCatalog, healthResponse] = await Promise.all([
          resourceClient.createCatalog(activeOptions, effectivePanelSize),
          resourceClient.health().catch(() => undefined),
        ]);
        if (cancelled || revision !== requestRevision.current) {return;}
        catalogRef.current = nextCatalog;
        setHealth(healthResponse?.providers ?? []);
        setEligibleCount(nextCatalog.count);
        setWarnings(nextCatalog.warnings ?? []);
        if (!nextCatalog.keys?.length) {
          setStatus('empty');
          setMessage(nextCatalog.warnings?.join(' ') || 'No artworks match the current filters.');
          return;
        }
        const dashboardUid = dashboardUidFromLocation();
        const key = rotationKey(dashboardUid, id, fingerprint);
        const saved = await rotationStorage.load(key);
        const blocked = loadBlockedKeys(dashboardUid, id);
        if (cancelled || revision !== requestRevision.current) {return;}
        const now = Date.now();
        const { state: rotation, reusedCurrent } = reconcileRotationState(
          saved,
          fingerprint,
          nextCatalog.snapshot,
          nextCatalog.keys,
          activeOptions.weightMode,
          activeOptions.providerWeights,
          now,
          nextCatalog.artists,
          blocked
        );
        rotationRef.current = rotation;
        await showNext(rotation, nextCatalog, reusedCurrent ? rotation.lastDisplayed : undefined, cancelled);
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
          const activeOptions = optionsRef.current;
          const { provider, id: providerId } = candidateParts(key);
          const artwork = nextCatalog.artworks?.find((item) => item.key === key) ?? await resourceClient.artwork(nextCatalog.snapshot, provider, providerId);
          const dimensions = imageSize(dimensionsRef.current.width, dimensionsRef.current.height);
          const imageUrl = resourceClient.imageUrl(provider, providerId, activeOptions.fit, dimensions.width, dimensions.height);
          await preloadImage(imageUrl);
          if (isCancelled || cancelledRef.current) {return;}
          setCurrent(artwork);
          setCurrentImage(imageUrl);
          rotation.nextChangeAt = cappedNextChangeAt(
            Date.now(),
            durationSeconds(activeOptions) * 1000,
            Boolean(preferredKey),
            rotation.nextChangeAt
          );
          setStatus('ready');
          markDisplayed(rotation, key);
          if (!manualPausedRef.current) {
            scheduleNextAdvance(rotation.nextChangeAt);
          }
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
      advanceRevision.current += 1;
      prefetchedRef.current = undefined;
      timerRef.current.stop();
    };
  }, [id, filterKey]);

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
    const nextDurationSec = durationSeconds(options);
    if (lastDurationSecondsRef.current === nextDurationSec) {return;}
    lastDurationSecondsRef.current = nextDurationSec;
    if (status !== 'ready' || manualPausedRef.current) {return;}
    const rotation = rotationRef.current;
    const activeCatalog = catalogRef.current;
    if (!rotation || !activeCatalog) {return;}
    const deadline = Date.now() + nextDurationSec * 1000;
    rotation.nextChangeAt = deadline;
    scheduleNextAdvance(deadline);
    if (fingerprintRef.current) {
      void rotationStorage.save(rotationKey(dashboardUidFromLocation(), id, fingerprintRef.current), rotation);
    }
  }, [options.duration, options.durationUnit]);

  useEffect(() => {
    const onVisibility = () => {
      if (document.visibilityState === 'visible' && !manualPausedRef.current) {timerRef.current.resume();}
    };
    document.addEventListener('visibilitychange', onVisibility);
    return () => document.removeEventListener('visibilitychange', onVisibility);
  }, []);

  async function refreshCatalogForRotation(currentRotation: RotationState): Promise<{ rotation: RotationState; catalog: CatalogResponse } | undefined> {
    const activeOptions = optionsRef.current;
    const freshCatalog = await resourceClient.createCatalog(activeOptions, effectivePanelSizeRef.current);
    if (cancelledRef.current || !freshCatalog.keys?.length) {return undefined;}
    catalogRef.current = freshCatalog;
    setEligibleCount(freshCatalog.count);
    setWarnings(freshCatalog.warnings ?? []);
    const dashboardUid = dashboardUidFromLocation();
    const blocked = loadBlockedKeys(dashboardUid, id);
    const { state: reconciled } = reconcileRotationState(
      currentRotation,
      fingerprintRef.current,
      freshCatalog.snapshot,
      freshCatalog.keys,
      activeOptions.weightMode,
      activeOptions.providerWeights,
      Date.now(),
      freshCatalog.artists,
      blocked
    );
    rotationRef.current = reconciled;
    prefetchedRef.current = undefined;
    return { rotation: reconciled, catalog: freshCatalog };
  }

  async function prefetchNext(rotation: RotationState, nextCatalog: CatalogResponse): Promise<void> {
    const blocked = rotation.blocked ?? [];
    const key = rotation.queue.slice(rotation.cursor).find((candidate) => !rotation.quarantined.includes(candidate) && !blocked.includes(candidate));
    if (!key || (prefetchedRef.current?.key === key && prefetchedRef.current.snapshot === nextCatalog.snapshot)) {return;}
    try {
      const { provider, id: providerId } = candidateParts(key);
      const artwork = nextCatalog.artworks?.find((item) => item.key === key) ?? await resourceClient.artwork(nextCatalog.snapshot, provider, providerId);
      const dimensions = imageSize(dimensionsRef.current.width, dimensionsRef.current.height);
      const imageUrl = resourceClient.imageUrl(provider, providerId, optionsRef.current.fit, dimensions.width, dimensions.height);
      await preloadImage(imageUrl);
      if (!cancelledRef.current) {prefetchedRef.current = { snapshot: nextCatalog.snapshot, key, artwork, imageUrl };}
    } catch {
      // The normal advance path handles snapshot refreshes or quarantining this key.
    }
  }

  async function advance(rotation: RotationState, nextCatalog: CatalogResponse): Promise<void> {
    const revision = ++advanceRevision.current;
    timerRef.current.stop();
    const activeOptions = optionsRef.current;

    const { result, rotation: finalRotation, catalog: finalCatalog } = await advanceRotationCandidate({
      rotation,
      catalog: nextCatalog,
      fingerprint: fingerprintRef.current,
      weightMode: activeOptions.weightMode,
      providerWeights: activeOptions.providerWeights,
      isAborted: () => cancelledRef.current || revision !== advanceRevision.current,
      onRotationUpdated: (updated) => {
        rotationRef.current = updated;
      },
      loadCandidate: async (key, activeCatalog) => {
        const currentOptions = optionsRef.current;
        const prepared =
          prefetchedRef.current?.key === key && prefetchedRef.current.snapshot === activeCatalog.snapshot
            ? prefetchedRef.current
            : undefined;
        prefetchedRef.current = undefined;
        if (prepared) {
          return { artwork: prepared.artwork, imageUrl: prepared.imageUrl };
        }
        const { provider, id: providerId } = candidateParts(key);
        const artwork = activeCatalog.artworks?.find((item) => item.key === key) ?? await resourceClient.artwork(activeCatalog.snapshot, provider, providerId);
        const dimensions = imageSize(dimensionsRef.current.width, dimensionsRef.current.height);
        const imageUrl = resourceClient.imageUrl(provider, providerId, currentOptions.fit, dimensions.width, dimensions.height);
        await preloadImage(imageUrl);
        return { artwork, imageUrl };
      },
      refreshCatalog: (currentRotation) => refreshCatalogForRotation(currentRotation),
    });

    if (cancelledRef.current || revision !== advanceRevision.current) {return;}

    if (result) {
      setCurrent(result.loaded.artwork);
      setCurrentImage(result.loaded.imageUrl);
      markDisplayed(result.rotation, result.key);
      result.rotation.nextChangeAt = Date.now() + durationSeconds(optionsRef.current) * 1000;
      if (!manualPausedRef.current) {
        scheduleNextAdvance(result.rotation.nextChangeAt);
      }
      void prefetchNext(result.rotation, result.catalog);
      await rotationStorage.save(rotationKey(dashboardUidFromLocation(), id, fingerprintRef.current), result.rotation);
      return;
    }

    // Keep the currently visible artwork and retry automatically after the next interval
    // instead of leaving the rotation timer permanently stopped after a transient failure.
    if (!manualPausedRef.current) {
      const retryAt = Date.now() + durationSeconds(optionsRef.current) * 1000;
      finalRotation.nextChangeAt = retryAt;
      catalogRef.current = finalCatalog;
      scheduleNextAdvance(retryAt);
    }
  }

  function handleNextClick(event: React.MouseEvent): void {
    event.preventDefault();
    event.stopPropagation();
    const rotation = rotationRef.current;
    const activeCatalog = catalogRef.current;
    if (rotation && activeCatalog) {
      timerRef.current.stop();
      void advance(rotation, activeCatalog);
    }
  }

  function handleTogglePause(event: React.MouseEvent): void {
    event.preventDefault();
    event.stopPropagation();
    const nextPaused = !manualPaused;
    setManualPaused(nextPaused);
    manualPausedRef.current = nextPaused;
    if (nextPaused) {
      pausedDeadlineRef.current = timerRef.current.getDeadline();
      timerRef.current.stop();
    } else {
      const rotation = rotationRef.current;
      const deadline = Date.now() + durationSeconds(optionsRef.current) * 1000;
      if (rotation) {
        rotation.nextChangeAt = deadline;
        if (fingerprintRef.current) {
          void rotationStorage.save(rotationKey(dashboardUidFromLocation(), id, fingerprintRef.current), rotation);
        }
      }
      scheduleNextAdvance(deadline);
    }
  }

  function handleHideClick(event: React.MouseEvent): void {
    event.preventDefault();
    event.stopPropagation();
    const rotation = rotationRef.current;
    const activeCatalog = catalogRef.current;
    if (!rotation || !activeCatalog || !current) {return;}
    blockKey(rotation, current.key);
    saveBlockedKeys(dashboardUidFromLocation(), id, rotation.blocked ?? []);
    timerRef.current.stop();
    void advance(rotation, activeCatalog);
  }

  const foreground = options.contrast === 'light' ? '#fff' : options.contrast === 'dark' ? '#111' : theme.colors.text.primary;
  const background = options.backgroundFill ? options.backgroundColor : 'transparent';
  const metadata = [
    options.showTitle && current?.title ? <div key="title" style={{ fontWeight: 600 }}>{current.title}</div> : null,
    options.showArtist && current?.artist ? <div key="artist">{current.artist}</div> : null,
    options.showDate && current?.dateDisplay ? <div key="date">{current.dateDisplay}</div> : null,
    options.showMuseum && current?.provider ? <div key="museum">{PROVIDER_LABELS[current.provider] ?? current.provider}</div> : null,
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
      if (options.pauseOnHover && !manualPaused) {
        const currentDeadline = timerRef.current.getDeadline();
        if (currentDeadline !== undefined) {
          pausedDeadlineRef.current = currentDeadline;
        }
        timerRef.current.stop();
      }
    }}
    onMouseLeave={() => {
      setHovered(false);
      if (options.pauseOnHover && !manualPaused && status === 'ready') {
        const deadline = pausedDeadlineRef.current ?? Date.now() + durationSeconds(optionsRef.current) * 1000;
        pausedDeadlineRef.current = undefined;
        scheduleNextAdvance(deadline);
      }
    }}
    style={{ position: 'relative', display: 'flex', flexDirection: 'column', width: '100%', height: '100%', overflow: 'hidden', background, color: foreground }}
  >
    {options.metadataPlacement === 'top' ? metadataBlock : null}
    {image}
    {options.metadataPlacement !== 'top' ? metadataBlock : null}
    {(hovered || manualPaused) && (
      <div
        role="toolbar"
        aria-label="Artwork controls"
        style={{ position: 'absolute', top: 8, left: 8, display: 'flex', gap: 6, zIndex: 2 }}
      >
        <button type="button" style={controlButtonStyle} onClick={handleTogglePause} aria-label={manualPaused ? 'Resume artwork rotation' : 'Pause artwork rotation'}>
          {manualPaused ? 'Resume' : 'Pause'}
        </button>
        <button type="button" style={controlButtonStyle} onClick={handleNextClick} aria-label="Next artwork">
          Next
        </button>
        <button type="button" style={controlButtonStyle} onClick={handleHideClick} aria-label="Hide this artwork">
          Hide
        </button>
      </div>
    )}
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
