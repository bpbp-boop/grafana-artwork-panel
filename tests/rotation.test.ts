import {
  advanceRotationCandidate,
  cappedNextChangeAt,
  isSnapshotExpiredError,
} from '../src/panel/rotation';
import { markDisplayed, newRotationState, nextUnseen, reconcileRotationState } from '../src/panel/shuffle';
import type { CatalogResponse } from '../src/panel/types';

describe('rotation recovery and deadlines', () => {
  it('identifies expired snapshot errors', () => {
    expect(isSnapshotExpiredError({ status: 404, message: 'catalog snapshot was not found or has expired' })).toBe(true);
    expect(isSnapshotExpiredError({ message: 'catalog snapshot has expired' })).toBe(true);
    expect(isSnapshotExpiredError({ status: 502, message: 'upstream failed' })).toBe(false);
    expect(isSnapshotExpiredError(new Error('network error'))).toBe(false);
  });

  it('caps reused deadlines to the active configured duration', () => {
    const now = 1_000_000;
    // Normal reload with 25s remaining out of 60s preserves the deadline.
    expect(cappedNextChangeAt(now, 60_000, true, now + 25_000)).toBe(now + 25_000);
    // Stale 9h deadline from an inflated duration gets capped immediately to 1h.
    expect(cappedNextChangeAt(now, 3_600_000, true, now + 9 * 3_600_000)).toBe(now + 3_600_000);
    // Expired or non-reused deadline schedules a full interval from now.
    expect(cappedNextChangeAt(now, 60_000, true, now - 1_000)).toBe(now + 60_000);
    expect(cappedNextChangeAt(now, 60_000, false, now + 25_000)).toBe(now + 60_000);
  });

  it('refreshes an expired snapshot on 404 without quarantining or repeating seen artworks', async () => {
    const keys = ['nga:1', 'nga:2', 'nga:3'];
    const initialCatalog: CatalogResponse = { snapshot: 'snap-expired', count: 3, keys };
    const freshCatalog: CatalogResponse = { snapshot: 'snap-fresh', count: 3, keys };
    const rotation = newRotationState('fp', 'snap-expired', keys, 'artwork', [], 1000, undefined, { next: () => 0.2 });

    const first = nextUnseen(rotation)!;
    markDisplayed(rotation, first);

    let refreshCalls = 0;
    const attempted: Array<{ snapshot: string; key: string }> = [];

    const outcome = await advanceRotationCandidate({
      rotation,
      catalog: initialCatalog,
      fingerprint: 'fp',
      weightMode: 'artwork',
      providerWeights: [],
      loadCandidate: async (key, catalog) => {
        attempted.push({ snapshot: catalog.snapshot, key });
        if (catalog.snapshot === 'snap-expired') {
          throw { status: 404, message: 'catalog snapshot was not found or has expired' };
        }
        return { title: `Loaded ${key}` };
      },
      refreshCatalog: async (currentRotation) => {
        refreshCalls += 1;
        const { state } = reconcileRotationState(
          currentRotation,
          'fp',
          freshCatalog.snapshot,
          freshCatalog.keys ?? [],
          'artwork',
          [],
          2000,
          undefined,
          [],
          { next: () => 0.4 }
        );
        return { rotation: state, catalog: freshCatalog };
      },
    });

    expect(refreshCalls).toBe(1);
    expect(outcome.result).toBeDefined();
    expect(outcome.catalog.snapshot).toBe('snap-fresh');
    expect(outcome.result?.key).not.toBe(first);
    expect(outcome.rotation.quarantined).toEqual([]);
    expect(attempted[0].snapshot).toBe('snap-expired');
    expect(attempted[1].snapshot).toBe('snap-fresh');
  });

  it('stops cleanly without infinite recursion if expired snapshot refresh fails', async () => {
    const keys = ['nga:1', 'nga:2', 'nga:3'];
    const catalog: CatalogResponse = { snapshot: 'snap-expired', count: 3, keys };
    const rotation = newRotationState('fp', 'snap-expired', keys, 'artwork', [], 1000, undefined, { next: () => 0.3 });

    let loadCalls = 0;
    let refreshCalls = 0;

    const outcome = await advanceRotationCandidate({
      rotation,
      catalog,
      fingerprint: 'fp',
      weightMode: 'artwork',
      providerWeights: [],
      loadCandidate: async () => {
        loadCalls += 1;
        throw { status: 404, message: 'catalog snapshot was not found or has expired' };
      },
      refreshCatalog: async () => {
        refreshCalls += 1;
        throw new Error('backend unavailable');
      },
    });

    expect(loadCalls).toBe(1);
    expect(refreshCalls).toBe(1);
    expect(outcome.result).toBeUndefined();
    expect(outcome.rotation.quarantined).toEqual([]);
  });

  it('bounds retries and cycle rollovers when all artworks fail to load', async () => {
    const keys = ['nga:1', 'nga:2', 'nga:3'];
    const catalog: CatalogResponse = { snapshot: 'snap-1', count: 3, keys };
    const rotation = newRotationState('fp', 'snap-1', keys, 'artwork', [], 1000, undefined, { next: () => 0.5 });

    let loadCalls = 0;
    const outcome = await advanceRotationCandidate({
      rotation,
      catalog,
      fingerprint: 'fp',
      weightMode: 'artwork',
      providerWeights: [],
      maxAttempts: 10,
      loadCandidate: async () => {
        loadCalls += 1;
        throw new Error('image failed');
      },
      refreshCatalog: async () => undefined,
    });

    expect(outcome.result).toBeUndefined();
    // Visits 3 keys in initial cycle + 3 keys after single rollover, then stops cleanly.
    expect(loadCalls).toBe(6);
  });

  it('quarantines a single broken artwork and advances to the next healthy candidate', async () => {
    const keys = ['nga:1', 'nga:2', 'nga:3'];
    const catalog: CatalogResponse = { snapshot: 'snap-1', count: 3, keys };
    const rotation = newRotationState('fp', 'snap-1', keys, 'artwork', [], 1000, undefined, { next: () => 0 });
    const badKey = rotation.queue[0];

    const outcome = await advanceRotationCandidate({
      rotation,
      catalog,
      fingerprint: 'fp',
      weightMode: 'artwork',
      providerWeights: [],
      loadCandidate: async (key) => {
        if (key === badKey) {
          throw new Error('broken upstream image');
        }
        return key;
      },
      refreshCatalog: async () => undefined,
    });

    expect(outcome.result?.key).toBe(rotation.queue[1]);
    expect(outcome.rotation.quarantined).toEqual([badKey]);
  });
});
