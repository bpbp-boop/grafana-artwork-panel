import type { ProviderWeight, ProviderWeightMode, RotationState } from './types';

export interface RandomSource { next(): number; }

export const secureRandom: RandomSource = {
  next() {
    const values = new Uint32Array(1);
    if (globalThis.crypto?.getRandomValues) {
      globalThis.crypto.getRandomValues(values);
      return values[0] / 0x100000000;
    }
    return Math.random();
  },
};

export function fisherYates<T>(items: readonly T[], random: RandomSource = secureRandom): T[] {
  const output = [...items];
  for (let index = output.length - 1; index > 0; index -= 1) {
    const swap = Math.floor(random.next() * (index + 1));
    [output[index], output[swap]] = [output[swap], output[index]];
  }
  return output;
}

function providerOf(key: string): string {
  const separator = key.indexOf(':');
  return separator < 0 ? key : key.slice(0, separator);
}

function normalizedArtist(artists: Record<string, string> | undefined, key: string): string {
  const raw = artists?.[key];
  if (!raw) {return '';}
  const norm = raw.trim().toLowerCase().replace(/\s+/g, ' ');
  if (!norm || norm === 'unknown' || norm === 'anonymous' || norm === 'unidentified') {return '';}
  return norm;
}

/**
 * Greedily spaces out artworks by the same artist so pure random shuffles don't
 * clump 2-3 paintings by the same artist back-to-back while preserving the exact
 * multiset of keys.
 */
export function spreadByArtist(
  queue: readonly string[],
  artists?: Record<string, string>,
  minGap = 12
): string[] {
  if (!artists || queue.length < 3 || minGap < 2) {
    return [...queue];
  }
  const remaining = [...queue];
  const output: string[] = [];
  const recent: string[] = [];
  const lookahead = Math.min(remaining.length, Math.max(minGap * 4, 48));

  while (remaining.length > 0) {
    let pickIndex = 0;
    const windowLimit = Math.min(remaining.length, lookahead);
    const firstArtist = normalizedArtist(artists, remaining[0]);
    if (firstArtist && recent.includes(firstArtist)) {
      let bestIndex = -1;
      let bestDistance = -1;
      for (let i = 1; i < windowLimit; i += 1) {
        const candidateArtist = normalizedArtist(artists, remaining[i]);
        if (!candidateArtist || !recent.includes(candidateArtist)) {
          bestIndex = i;
          break;
        }
        const lastPos = recent.lastIndexOf(candidateArtist);
        const distance = recent.length - lastPos;
        if (distance > bestDistance) {
          bestDistance = distance;
          bestIndex = i;
        }
      }
      if (bestIndex >= 0) {
        pickIndex = bestIndex;
      }
    }
    const [picked] = remaining.splice(pickIndex, 1);
    output.push(picked);
    const artist = normalizedArtist(artists, picked);
    recent.push(artist);
    if (recent.length > minGap) {
      recent.shift();
    }
  }
  return output;
}

function interleaveProviders(keys: readonly string[], mode: ProviderWeightMode, weights: ProviderWeight[], random: RandomSource): string[] {
  const groups = new Map<string, string[]>();
  for (const key of keys) {
    const provider = providerOf(key);
    const group = groups.get(provider) ?? [];
    group.push(key);
    groups.set(provider, group);
  }
  const shuffled = [...groups.entries()].map(([provider, values]) => [provider, fisherYates(values, random)] as const);
  shuffled.sort(() => random.next() - 0.5);
  const output: string[] = [];
  const custom = new Map(weights.map((item) => [item.provider, Math.max(0, item.weight)]));
  while (shuffled.some(([, values]) => values.length > 0)) {
    const available = shuffled.filter(([, values]) => values.length > 0);
    let chosen = available[0];
    if (mode === 'custom') {
      const weighted = available.map(([provider, values]) => [provider, values, custom.get(provider) ?? 1] as const);
      const total = weighted.reduce((sum, [, , weight]) => sum + weight, 0);
      let target = random.next() * (total || weighted.length);
      const selected = weighted.find(([, , weight]) => {
        target -= weight || (total ? 0 : 1);
        return target <= 0;
      });
      if (selected) {chosen = [selected[0], selected[1]];}
    } else if (mode === 'provider') {
      // Dampen small-provider exhaustion by weighting proportionally to sqrt(remaining)
      // when one provider has far fewer works than others, while still giving smaller
      // collections strong regular representation.
      const weighted = available.map(([provider, values]) => [provider, values, Math.sqrt(values.length)] as const);
      const total = weighted.reduce((sum, [, , weight]) => sum + weight, 0);
      let target = random.next() * total;
      const selected = weighted.find(([, , weight]) => {
        target -= weight;
        return target <= 0;
      });
      if (selected) {chosen = [selected[0], selected[1]];}
    }
    output.push(chosen[1].shift() as string);
  }
  return output;
}

export function createShuffle(
  keys: readonly string[],
  mode: ProviderWeightMode = 'artwork',
  weights: ProviderWeight[] = [],
  random: RandomSource = secureRandom,
  previousLast?: string,
  artists?: Record<string, string>
): string[] {
  if (keys.length < 2) {return [...keys];}
  const base = mode === 'artwork' ? fisherYates(keys, random) : interleaveProviders(keys, mode, weights, random);
  const shuffled = artists ? spreadByArtist(base, artists) : base;
  if (previousLast && shuffled[0] === previousLast) {
    const alternative = shuffled.findIndex((key, index) => index > 0 && key !== previousLast);
    if (alternative > 0) {[shuffled[0], shuffled[alternative]] = [shuffled[alternative], shuffled[0]];}
  }
  return shuffled;
}

export function nextUnseen(state: RotationState): string | undefined {
  const blocked = state.blocked ?? [];
  while (state.cursor < state.queue.length) {
    const key = state.queue[state.cursor];
    state.cursor += 1;
    if (!state.quarantined.includes(key) && !blocked.includes(key)) {return key;}
  }
  return undefined;
}

export function markDisplayed(state: RotationState, key: string): void {
  state.lastDisplayed = key;
  const seen = state.seen ?? [];
  if (!seen.includes(key)) {
    seen.push(key);
    if (seen.length > 20000) {
      seen.splice(0, seen.length - 20000);
    }
  }
  state.seen = seen;
}

export function blockKey(state: RotationState, key: string): void {
  const blocked = state.blocked ?? [];
  if (!blocked.includes(key)) {
    blocked.push(key);
  }
  state.blocked = blocked;
}

export function newRotationState(
  fingerprint: string,
  snapshot: string,
  keys: readonly string[],
  mode: ProviderWeightMode,
  weights: ProviderWeight[],
  now: number,
  previousLast?: string,
  random: RandomSource = secureRandom,
  artists?: Record<string, string>,
  blocked: readonly string[] = []
): RotationState {
  const blockedSet = new Set(blocked);
  const eligible = blockedSet.size > 0 ? keys.filter((key) => !blockedSet.has(key)) : keys;
  const pool = eligible.length > 0 ? eligible : keys;
  return {
    version: 1,
    filterFingerprint: fingerprint,
    catalogSnapshot: snapshot,
    queue: createShuffle(pool, mode, weights, random, previousLast, artists),
    cursor: 0,
    nextChangeAt: now,
    quarantined: [],
    seen: [],
    ...(blocked.length > 0 ? { blocked: [...blocked] } : {}),
    ...(previousLast ? { lastDisplayed: previousLast } : {}),
  };
}

/**
 * Preserves rotation progress across daily backend snapshot refreshes or restarts
 * by tracking seen artwork keys rather than discarding the queue when the random
 * snapshot ID changes.
 */
export function reconcileRotationState(
  saved: RotationState | undefined,
  fingerprint: string,
  snapshot: string,
  keys: readonly string[],
  mode: ProviderWeightMode,
  weights: ProviderWeight[],
  now: number,
  artists?: Record<string, string>,
  blocked: readonly string[] = [],
  random: RandomSource = secureRandom
): { state: RotationState; reusedCurrent: boolean } {
  const mergedBlocked = [...new Set([...(saved?.blocked ?? []), ...blocked])];
  const blockedSet = new Set(mergedBlocked);
  const keySet = new Set(keys);

  if (!saved || saved.filterFingerprint !== fingerprint || saved.queue.length === 0) {
    return {
      state: newRotationState(fingerprint, snapshot, keys, mode, weights, now, saved?.lastDisplayed, random, artists, mergedBlocked),
      reusedCurrent: false,
    };
  }

  // Exact same snapshot: keep queue and cursor intact (filtering out any newly blocked keys).
  if (saved.catalogSnapshot === snapshot) {
    const state: RotationState = {
      ...saved,
      seen: [...(saved.seen ?? [])],
      blocked: mergedBlocked,
    };
    const canKeepCurrent = Boolean(state.lastDisplayed && !blockedSet.has(state.lastDisplayed) && keySet.has(state.lastDisplayed) && state.nextChangeAt > now);
    return { state, reusedCurrent: canKeepCurrent };
  }

  // Snapshot ID changed (e.g. daily refresh or backend restart): carry over seen
  // history so already-displayed works are NOT repeated until the cycle finishes!
  const seenList = saved.seen?.length ? [...saved.seen] : saved.queue.slice(0, saved.cursor);
  const seenSet = new Set(seenList);
  if (saved.lastDisplayed) {
    seenSet.add(saved.lastDisplayed);
  }

  const remainingExisting = saved.queue
    .slice(saved.cursor)
    .filter((key) => keySet.has(key) && !seenSet.has(key) && !blockedSet.has(key));
  const remainingSet = new Set(remainingExisting);
  const newlyAdded = keys.filter((key) => !seenSet.has(key) && !remainingSet.has(key) && !blockedSet.has(key));

  const combinedRemaining = newlyAdded.length > 0
    ? createShuffle([...remainingExisting, ...newlyAdded], mode, weights, random, saved.lastDisplayed, artists)
    : remainingExisting;

  if (combinedRemaining.length === 0) {
    return {
      state: newRotationState(fingerprint, snapshot, keys, mode, weights, now, saved.lastDisplayed, random, artists, mergedBlocked),
      reusedCurrent: false,
    };
  }

  const canKeepCurrent = Boolean(saved.lastDisplayed && !blockedSet.has(saved.lastDisplayed) && keySet.has(saved.lastDisplayed) && saved.nextChangeAt > now);
  return {
    state: {
      version: 1,
      filterFingerprint: fingerprint,
      catalogSnapshot: snapshot,
      queue: combinedRemaining,
      cursor: 0,
      nextChangeAt: canKeepCurrent ? saved.nextChangeAt : now,
      quarantined: [],
      seen: [...seenSet],
      ...(mergedBlocked.length > 0 ? { blocked: mergedBlocked } : {}),
      ...(saved.lastDisplayed ? { lastDisplayed: saved.lastDisplayed } : {}),
    },
    reusedCurrent: canKeepCurrent,
  };
}
