import type { RotationState } from './types';
import { APP_ID } from './api';

export interface RotationStorage {
  load(key: string): Promise<RotationState | undefined>;
  save(key: string, value: RotationState): Promise<void>;
}

const localKey = (key: string) => `grafana:${APP_ID}:rotation:${key}`;
const blockedLocalKey = (dashboardUid: string | undefined, panelId: string | number | undefined) =>
  `grafana:${APP_ID}:blocked:${dashboardUid ?? 'unknown-dashboard'}:${panelId ?? 'unknown-panel'}`;

function validState(value: unknown): value is RotationState {
  if (!value || typeof value !== 'object') {return false;}
  const candidate = value as Partial<RotationState>;
  return candidate.version === 1 && typeof candidate.filterFingerprint === 'string' && typeof candidate.catalogSnapshot === 'string' && Array.isArray(candidate.queue) && typeof candidate.cursor === 'number' && Array.isArray(candidate.quarantined) && typeof candidate.nextChangeAt === 'number';
}

export function loadBlockedKeys(dashboardUid: string | undefined, panelId: string | number | undefined): string[] {
  try {
    const raw = globalThis.localStorage?.getItem(blockedLocalKey(dashboardUid, panelId));
    if (!raw) {return [];}
    const parsed: unknown = JSON.parse(raw);
    if (Array.isArray(parsed)) {
      return parsed.filter((item): item is string => typeof item === 'string' && item.length > 0);
    }
  } catch {
    // Private browsing or disabled storage.
  }
  return [];
}

export function saveBlockedKeys(dashboardUid: string | undefined, panelId: string | number | undefined, keys: readonly string[]): void {
  try {
    globalThis.localStorage?.setItem(blockedLocalKey(dashboardUid, panelId), JSON.stringify([...new Set(keys)]));
  } catch {
    // Ignore storage quota / privacy restrictions.
  }
}

/** Stores rotation state locally; Grafana 12 does not expose a user-storage API. */
export class GrafanaRotationStorage implements RotationStorage {
  async load(key: string): Promise<RotationState | undefined> {
    try {
      const value = globalThis.localStorage?.getItem(localKey(key));
      if (value) {
        const parsed: unknown = JSON.parse(value);
        if (validState(parsed)) {return parsed;}
      }
    } catch {
      // Private browsing and disabled storage are both valid viewer environments.
    }
    return undefined;
  }

  async save(key: string, value: RotationState): Promise<void> {
    try {
      globalThis.localStorage?.setItem(localKey(key), JSON.stringify(value));
    } catch {
      // Rotation remains in memory for this panel instance.
    }
  }
}
export function dashboardUidFromLocation(): string | undefined {
  const match = globalThis.location?.pathname.match(/\/d\/([^/]+)/);
  return match?.[1];
}


export const rotationStorage = new GrafanaRotationStorage();
export const rotationKey = (dashboardUid: string | undefined, panelId: string | number | undefined, fingerprint: string): string => `${dashboardUid ?? 'unknown-dashboard'}:${panelId ?? 'unknown-panel'}:${fingerprint}`;
