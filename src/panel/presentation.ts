import type { Artwork } from './types';

export interface ArtworkPresentation { src: string; alt: string; }

export function artworkPresentation(artwork: Artwork, imageUrl: string, altText = ''): ArtworkPresentation {
  return { src: imageUrl, alt: altText || artwork.image.altText || artwork.title || 'Artwork' };
}
