import { createShuffle, fisherYates, newRotationState, nextUnseen, type RandomSource } from '../src/panel/shuffle';

const predictable: RandomSource = { next: (() => { let value = 0; return () => (value = (value + 0.37) % 1); })() };

describe('shuffle bag', () => {
  it('uses every candidate exactly once per cycle', () => {
    const keys = ['met:1', 'met:2', 'smk:3', 'cleveland:4'];
    const queue = createShuffle(keys, 'artwork', [], predictable);
    expect(new Set(queue)).toEqual(new Set(keys));
    expect(queue).toHaveLength(keys.length);
  });

  it('avoids the previous cycle final item at the next cycle start', () => {
    const queue = createShuffle(['a:1', 'a:2', 'a:3'], 'artwork', [], { next: () => 0 }, 'a:1');
    expect(queue[0]).not.toBe('a:1');
  });
  it('rolls over without repeating the previous cycle final item', () => {
    const state = newRotationState('f', 's', ['a:1', 'a:2'], 'artwork', [], 0, 'a:1', { next: () => 0 });
    const first = nextUnseen(state);
    expect(first).not.toBe('a:1');
    expect(state.cursor).toBe(1);
  });

  it('preserves all records while allowing provider weighting', () => {
    const keys = ['a:1', 'a:2', 'a:3', 'b:1'];
    const queue = createShuffle(keys, 'provider', [], { next: () => 0.5 });
    expect([...queue].sort()).toEqual([...keys].sort());
  });

  it('advances only through non-quarantined candidates', () => {
    const state = newRotationState('f', 's', ['a:1', 'a:2'], 'artwork', [], 0, undefined, { next: () => 0 });
    state.quarantined.push(state.queue[0]);
    expect(nextUnseen(state)).toBe(state.queue[1]);
    expect(state.cursor).toBe(2);
  });

  it('fisher-yates is deterministic with a fixed source', () => {
    expect(fisherYates([1, 2, 3], { next: () => 0 })).toEqual([2, 3, 1]);
  });
});
