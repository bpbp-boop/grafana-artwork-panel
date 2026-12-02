import type { ArtworkPanelOptions } from './types';
import { filterPayload } from './options';

function stable(value: unknown): string {
  if (Array.isArray(value)) {return `[${value.map(stable).sort().join(',')}]`;}
  if (value && typeof value === 'object') {
    return `{${Object.keys(value as Record<string, unknown>).sort().map((key) => `${JSON.stringify(key)}:${stable((value as Record<string, unknown>)[key])}`).join(',')}}`;
  }
  return JSON.stringify(value);
}

/** Stable canonical payload used for rotation isolation and backend cache keys. */
export function canonicalFilterJson(options: ArtworkPanelOptions, panelSize?: { width: number; height: number }): string {
  return stable(filterPayload(options, panelSize));
}

export async function filterFingerprint(options: ArtworkPanelOptions, panelSize?: { width: number; height: number }): Promise<string> {
  const input = new TextEncoder().encode(canonicalFilterJson(options, panelSize));
  if (globalThis.crypto?.subtle) {
    const digest = await globalThis.crypto.subtle.digest('SHA-256', input);
    return Array.from(new Uint8Array(digest), (byte) => byte.toString(16).padStart(2, '0')).join('');
  }
  // Deterministic fallback for older embedded browsers; the backend remains authoritative.
  let hash = 2166136261;
  for (const byte of input) {hash = Math.imul(hash ^ byte, 16777619);}
  return `fnv1a-${(hash >>> 0).toString(16).padStart(8, '0')}`;
}
