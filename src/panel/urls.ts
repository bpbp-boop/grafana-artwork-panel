import { config } from '@grafana/runtime';

export function appSubpath(): string {
  const configured = config.appSubUrl ?? '';
  if (!configured || configured === '/') {
    return '';
  }
  return `/${configured.replace(/^\/+|\/+$/g, '')}`;
}

export function grafanaApiPath(path: string): string {
  return `/${path.replace(/^\/+/, '')}`;
}

export function grafanaResourcePath(path: string): string {
  return `${appSubpath()}/${path.replace(/^\/+/, '')}`;
}
