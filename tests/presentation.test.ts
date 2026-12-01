import { artworkPresentation } from '../src/panel/presentation';
import type { Artwork } from '../src/panel/types';

const artwork: Artwork = {
  key: 'met:42', provider: 'met', providerId: '42', title: 'A painted study', artistCountries: [], artistRegions: [],
  workTypes: ['painting'], media: [], subjects: [], rawTags: [], places: [], styles: [], publicDomain: true,
  sourceUrl: 'https://example.test/42', attribution: 'The Met', image: { kind: 'iiif', providerAssetId: '42', altText: 'A painted study' },
};

test('initial catalog artwork presentation contains the preloaded same-origin image URL', () => {
  const presentation = artworkPresentation(artwork, '/api/plugins/boden-artwork-app/resources/images/met/42?fit=contain');
  expect(presentation.src).toContain('/api/plugins/boden-artwork-app/resources/images/met/42');
  expect(presentation.alt).toBe('A painted study');
});
