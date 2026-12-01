jest.mock('@grafana/runtime', () => ({
  config: { appSubUrl: '/grafana' },
  getBackendSrv: jest.fn(),
}));

import { GrafanaRotationStorage } from '../src/panel/storage';
import type { RotationState } from '../src/panel/types';

const state: RotationState = {
  version: 1,
  filterFingerprint: 'fingerprint',
  catalogSnapshot: 'snapshot',
  queue: ['met:1'],
  cursor: 0,
  nextChangeAt: 1,
  quarantined: [],
};

const stored = new Map<string, string>();
Object.defineProperty(globalThis, 'localStorage', {
  value: {
    clear: () => stored.clear(),
    getItem: (key: string) => stored.get(key) ?? null,
    setItem: (key: string, value: string) => stored.set(key, value),
  },
  configurable: true,
});

describe('Grafana rotation storage', () => {
  beforeEach(() => {
    localStorage.clear();
  });

  it('persists and loads rotation state from browser-local storage', async () => {
    const storage = new GrafanaRotationStorage();
    await storage.save('dashboard:panel', state);

    expect(localStorage.getItem('grafana:boden-artwork-app:rotation:dashboard:panel')).toBe(JSON.stringify(state));
    await expect(storage.load('dashboard:panel')).resolves.toEqual(state);
  });

  it('ignores malformed local state', async () => {
    localStorage.setItem('grafana:boden-artwork-app:rotation:dashboard:panel', '{"version":2}');
    await expect(new GrafanaRotationStorage().load('dashboard:panel')).resolves.toBeUndefined();
  });
});
