jest.mock('@grafana/runtime', () => ({ config: { appSubUrl: '' } }));

import { config } from '@grafana/runtime';
import { grafanaApiPath, grafanaResourcePath } from '../src/panel/urls';

test('keeps backend service API paths origin-relative for Grafana subpaths', () => {
  const previous = config.appSubUrl;
  config.appSubUrl = '/grafana/';
  expect(grafanaApiPath('/api/plugins/boden-artwork-app/resources/health')).toBe('/api/plugins/boden-artwork-app/resources/health');
  config.appSubUrl = previous;
});

test('prefixes direct resource URLs with configured appSubUrl', () => {
  const previous = config.appSubUrl;
  config.appSubUrl = '/grafana/';
  expect(grafanaResourcePath('/api/plugins/boden-artwork-app/resources/health')).toBe('/grafana/api/plugins/boden-artwork-app/resources/health');
  config.appSubUrl = previous;
});

test('does not add a duplicate slash for root deployments', () => {
  const previous = config.appSubUrl;
  config.appSubUrl = '';
  expect(grafanaResourcePath('api/plugins/boden-artwork-app/resources/health')).toBe('/api/plugins/boden-artwork-app/resources/health');
  config.appSubUrl = previous;
});
