import { newRotationState, nextUnseen } from './shuffle';
import type { CatalogResponse, ProviderWeight, ProviderWeightMode, RotationState } from './types';

export function isSnapshotExpiredError(error: unknown): boolean {
  if (!error || typeof error !== 'object') {return false;}
  const candidate = error as { status?: number; message?: string };
  if (candidate.status === 404) {return true;}
  return typeof candidate.message === 'string' && /snapshot.*(not found|expired)/i.test(candidate.message);
}

/**
 * Computes the next rotation deadline while capping any reused deadline to the
 * current configured duration so lowering duration (or recovering from a stale
 * long deadline in localStorage) takes effect immediately on reload.
 */
export function cappedNextChangeAt(
  now: number,
  durationMs: number,
  reuseCurrent: boolean,
  savedNextChangeAt?: number
): number {
  const maxDeadline = now + durationMs;
  if (reuseCurrent && typeof savedNextChangeAt === 'number' && savedNextChangeAt > now) {
    return Math.min(savedNextChangeAt, maxDeadline);
  }
  return maxDeadline;
}

export interface AdvanceRotationParams<TLoaded> {
  rotation: RotationState;
  catalog: CatalogResponse;
  fingerprint: string;
  weightMode: ProviderWeightMode;
  providerWeights: ProviderWeight[];
  now?: () => number;
  maxAttempts?: number;
  isAborted?: () => boolean;
  onRotationUpdated?: (rotation: RotationState) => void;
  loadCandidate: (key: string, catalog: CatalogResponse) => Promise<TLoaded>;
  refreshCatalog: (
    rotation: RotationState
  ) => Promise<{ rotation: RotationState; catalog: CatalogResponse } | undefined>;
}

export interface AdvanceRotationResult<TLoaded> {
  key: string;
  loaded: TLoaded;
  rotation: RotationState;
  catalog: CatalogResponse;
}

/**
 * Iteratively selects and loads the next unseen artwork with bounded retries,
 * at most one cycle rollover, and automatic one-shot catalog refresh when a
 * backend snapshot expires (e.g. after SnapshotTTL or a backend restart).
 */
export async function advanceRotationCandidate<TLoaded>(
  params: AdvanceRotationParams<TLoaded>
): Promise<{ result?: AdvanceRotationResult<TLoaded>; rotation: RotationState; catalog: CatalogResponse }> {
  const now = params.now ?? Date.now;
  let activeRotation = params.rotation;
  let activeCatalog = params.catalog;
  let refreshedSnapshot = false;
  let rolledOver = false;
  let attempts = 0;
  const maxAttempts = params.maxAttempts ?? Math.min(Math.max(activeCatalog.keys?.length ?? 1, 1), 25);

  while (!params.isAborted?.() && attempts < maxAttempts) {
    let key = nextUnseen(activeRotation);
    if (!key) {
      if (rolledOver) {break;}
      rolledOver = true;
      activeRotation = newRotationState(
        params.fingerprint,
        activeCatalog.snapshot,
        activeCatalog.keys ?? [],
        params.weightMode,
        params.providerWeights,
        now(),
        activeRotation.lastDisplayed,
        undefined,
        activeCatalog.artists,
        activeRotation.blocked ?? []
      );
      params.onRotationUpdated?.(activeRotation);
      key = nextUnseen(activeRotation);
      if (!key) {break;}
    }

    try {
      const loaded = await params.loadCandidate(key, activeCatalog);
      if (params.isAborted?.()) {
        return { rotation: activeRotation, catalog: activeCatalog };
      }
      return {
        result: { key, loaded, rotation: activeRotation, catalog: activeCatalog },
        rotation: activeRotation,
        catalog: activeCatalog,
      };
    } catch (error) {
      if (params.isAborted?.()) {
        return { rotation: activeRotation, catalog: activeCatalog };
      }
      if (isSnapshotExpiredError(error) && !refreshedSnapshot) {
        refreshedSnapshot = true;
        if (activeRotation.cursor > 0 && activeRotation.queue[activeRotation.cursor - 1] === key) {
          activeRotation.cursor -= 1;
        }
        try {
          const refreshed = await params.refreshCatalog(activeRotation);
          if (refreshed) {
            activeRotation = refreshed.rotation;
            activeCatalog = refreshed.catalog;
            params.onRotationUpdated?.(activeRotation);
            rolledOver = false;
            continue;
          }
        } catch {
          // Fall through so caller can keep current artwork and retry on next interval.
        }
        break;
      }
      if (!activeRotation.quarantined.includes(key)) {
        activeRotation.quarantined.push(key);
      }
      attempts += 1;
    }
  }

  return { rotation: activeRotation, catalog: activeCatalog };
}
