import { firstValueFrom } from 'rxjs';
import { getBackendSrv } from '@grafana/runtime';
import type {
  Artwork, ArtworkPanelOptions, CapabilitiesResponse, CatalogResponse, HealthResponse, PreviewResponse, ResourceError,
} from './types';
import { filterPayload } from './options';
import { grafanaApiPath, grafanaResourcePath } from './urls';

export const APP_ID = 'boden-artwork-app';
export function resourceUrl(path: string): string {
  return grafanaResourcePath(`api/plugins/${APP_ID}/resources/${path}`);
}

async function request<T>(path: string, init: { method?: 'GET' | 'POST'; data?: unknown } = {}): Promise<T> {
  try {
    const response = await firstValueFrom(getBackendSrv().fetch<T>({
      url: grafanaApiPath(`api/plugins/${APP_ID}/resources/${path}`),
      method: init.method ?? 'GET',
      ...(init.data === undefined ? {} : { data: init.data }),
    }));
    return response.data;
  } catch (error) {
    const candidate = error as { data?: { error?: { message?: string } }; status?: number; message?: string };
    const message = candidate.data?.error?.message ?? candidate.message ?? 'Artwork service is unavailable';
    const resourceError: ResourceError = { status: candidate.status, message };
    throw resourceError;
  }
}

export interface ArtworkResourceClient {
  health(): Promise<HealthResponse>;
  capabilities(): Promise<CapabilitiesResponse>;
  preview(options: ArtworkPanelOptions, panelSize?: { width: number; height: number }): Promise<PreviewResponse>;
  createCatalog(options: ArtworkPanelOptions, panelSize?: { width: number; height: number }): Promise<CatalogResponse>;
  artwork(snapshot: string, provider: string, id: string): Promise<Artwork>;
  imageUrl(provider: string, id: string, fit: string, width?: number, height?: number): string;
}

export const resourceClient: ArtworkResourceClient = {
  health: () => request<HealthResponse>('health'),
  capabilities: () => request<CapabilitiesResponse>('capabilities'),
  preview: (options, panelSize) => request<PreviewResponse>('catalogs/preview', { method: 'POST', data: { filter: filterPayload(options, panelSize), limit: 12 } }).then((value) => ({
    ...value,
    count: value.count ?? (value as PreviewResponse & { eligibleCount?: number }).eligibleCount ?? 0,
    samples: value.samples ?? [],
  })),
  createCatalog: (options, panelSize) => request<CatalogResponse>('catalogs', { method: 'POST', data: { filter: filterPayload(options, panelSize) } }).then((value) => ({
    ...value,
    count: value.count ?? (value as CatalogResponse & { total?: number }).total ?? value.keys?.length ?? 0,
    keys: value.keys ?? (value as CatalogResponse & { candidateKeys?: string[] }).candidateKeys ?? [],
  })),
  artwork: (snapshot, provider, id) => request<{ artwork: Artwork }>(`catalogs/${encodeURIComponent(snapshot)}/artworks/${encodeURIComponent(provider)}/${encodeURIComponent(id)}`).then((value) => value.artwork),
  imageUrl: (provider, id, fit, width, height) => {
    const query = new URLSearchParams({ fit, ...(width ? { width: String(Math.ceil(width)) } : {}), ...(height ? { height: String(Math.ceil(height)) } : {}) });
    return resourceUrl(`images/${encodeURIComponent(provider)}/${encodeURIComponent(id)}?${query.toString()}`);
  },
};

export { request as requestResource };
