import {
  blockKey,
  createShuffle,
  fisherYates,
  markDisplayed,
  newRotationState,
  nextUnseen,
  reconcileRotationState,
  spreadByArtist,
  type RandomSource,
} from '../src/panel/shuffle';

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

  it('spaces out works by the same artist without dropping or duplicating keys', () => {
    const queue = ['a:1', 'a:2', 'a:3', 'b:1', 'c:1', 'd:1', 'e:1', 'f:1', 'g:1'];
    const artists = {
      'a:1': 'J.M.W. Turner',
      'a:2': 'J.M.W. Turner',
      'a:3': 'J.M.W. Turner',
      'b:1': 'Arthur Streeton',
      'c:1': 'John Constable',
      'd:1': 'Canaletto',
      'e:1': 'Claude Monet',
      'f:1': 'Tom Roberts',
      'g:1': 'Albert Bierstadt',
    };
    const spaced = spreadByArtist(queue, artists, 4);
    expect([...spaced].sort()).toEqual([...queue].sort());
    const turnerPositions = spaced.map((k, i) => (artists[k as keyof typeof artists] === 'J.M.W. Turner' ? i : -1)).filter((i) => i >= 0);
    expect(turnerPositions[1] - turnerPositions[0]).toBeGreaterThanOrEqual(3);
    expect(turnerPositions[2] - turnerPositions[1]).toBeGreaterThanOrEqual(3);
  });

  it('preserves seen history across backend snapshot refreshes and skips blocked keys', () => {
    const initial = newRotationState('fp', 'snap-1', ['a:1', 'a:2', 'a:3', 'a:4'], 'artwork', [], 1000, undefined, { next: () => 0.25 });
    const first = nextUnseen(initial)!;
    markDisplayed(initial, first);
    const second = nextUnseen(initial)!;
    markDisplayed(initial, second);
    blockKey(initial, 'a:4');

    const { state } = reconcileRotationState(
      initial,
      'fp',
      'snap-2',
      ['a:1', 'a:2', 'a:3', 'a:4', 'a:5'],
      'artwork',
      [],
      2000,
      undefined,
      ['a:4'],
      { next: () => 0.5 }
    );
    expect(state.catalogSnapshot).toBe('snap-2');
    expect(state.queue).not.toContain(first);
    expect(state.queue).not.toContain(second);
    expect(state.queue).not.toContain('a:4');
    expect(state.queue).toContain('a:5');
  });
});
