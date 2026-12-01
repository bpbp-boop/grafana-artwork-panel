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
      chosen = available[Math.floor(random.next() * available.length)];
    }
    output.push(chosen[1].shift() as string);
  }
  return output;
}

export function createShuffle(keys: readonly string[], mode: ProviderWeightMode = 'artwork', weights: ProviderWeight[] = [], random: RandomSource = secureRandom, previousLast?: string): string[] {
  if (keys.length < 2) {return [...keys];}
  const shuffled = mode === 'artwork' ? fisherYates(keys, random) : interleaveProviders(keys, mode, weights, random);
  if (previousLast && shuffled[0] === previousLast) {
    const alternative = shuffled.findIndex((key, index) => index > 0 && key !== previousLast);
    if (alternative > 0) {[shuffled[0], shuffled[alternative]] = [shuffled[alternative], shuffled[0]];}
  }
  return shuffled;
}

export function nextUnseen(state: RotationState): string | undefined {
  while (state.cursor < state.queue.length) {
    const key = state.queue[state.cursor];
    state.cursor += 1;
    if (!state.quarantined.includes(key)) {return key;}
  }
  return undefined;
}

export function newRotationState(fingerprint: string, snapshot: string, keys: readonly string[], mode: ProviderWeightMode, weights: ProviderWeight[], now: number, previousLast?: string, random: RandomSource = secureRandom): RotationState {
  return {
    version: 1,
    filterFingerprint: fingerprint,
    catalogSnapshot: snapshot,
    queue: createShuffle(keys, mode, weights, random, previousLast),
    cursor: 0,
    nextChangeAt: now,
    quarantined: [],
    ...(previousLast ? { lastDisplayed: previousLast } : {}),
  };
}
