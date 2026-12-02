export type DateMatchMode = 'overlap' | 'contained';
export type UnknownDateMode = 'include' | 'exclude';
export type ProviderWeightMode = 'artwork' | 'provider' | 'custom';
export type Transition = 'none' | 'crossfade';
export type ImageFit = 'contain' | 'cover' | 'natural';
export type MetadataPlacement = 'bottom' | 'top' | 'overlay';
export type ContrastMode = 'auto' | 'light' | 'dark';
export type Orientation = 'any' | 'auto' | 'landscape' | 'portrait' | 'square';
export type CuratedPreset =
  | 'custom'
  | 'classic-views'
  | 'historic-australia'
  | 'maritime-ships'
  | 'portraits-figures'
  | 'still-life-botanical'
  | 'open-gallery';

export interface NamespacedTag { namespace: string; value: string; }
export interface RightsStatement { label: string; url?: string; }
export interface ImageDescriptor {
  kind: 'direct' | 'iiif'; providerAssetId: string; width?: number; height?: number; altText?: string;
}
export interface Artwork {
  key: string; provider: string; providerId: string; title: string; artist?: string;
  artistCountries: string[]; artistRegions: string[]; dateDisplay?: string;
  yearEarliest?: number; yearLatest?: number; workTypes: string[]; media: string[];
  subjects: string[]; rawTags: NamespacedTag[]; places: string[]; styles: string[];
  publicDomain: boolean | null; rights?: RightsStatement; sourceUrl: string;
  attribution: string; image: ImageDescriptor;
}
export interface ProviderWeight { provider: string; weight: number; }
export interface ArtworkFilter {
  providers: string[]; workTypes: string[]; yearMin?: number; yearMax?: number;
  dateMatch: DateMatchMode; unknownDates: UnknownDateMode; subjects: string[];
  includeTags: string[]; includeTagsMatch: 'any' | 'all'; excludeTags: string[];
  excludeReligious: boolean; excludePortraits?: boolean; artistsInclude: string[]; artistsExclude: string[];
  artistCountries: string[]; artistRegions: string[]; publicDomainOnly: boolean;
  orientation: Orientation; minWidth: number; minHeight: number; includeIncomplete: boolean;
}
export interface ArtworkPanelOptions {
  preset?: CuratedPreset;
  duration: number; durationUnit: 'seconds' | 'minutes' | 'hours'; transition: Transition;
  fit: ImageFit; backgroundFill: boolean; backgroundColor: string; pauseOnHover: boolean;
  showTitle: boolean; showArtist: boolean; showDate: boolean; showMuseum: boolean;
  showAttribution: boolean; metadataPlacement: MetadataPlacement; contrast: ContrastMode;
  metadataBackground: boolean; clickable: boolean; tooltip: boolean; altText: string;
  weightMode: ProviderWeightMode; providerWeights: ProviderWeight[]; filter: ArtworkFilter;
  schemaVersion: number;
}
export interface ProviderCapability {
  id: string; name: string; enabled?: boolean; supports?: Record<string, boolean>;
  workTypes?: string[]; limitations?: string[];
}
export interface ProviderHealth {
  provider: string; status: 'healthy' | 'degraded' | 'unavailable'; message?: string; latencyMs?: number;
}
export interface HealthResponse { status: string; providers?: ProviderHealth[]; }
export interface CapabilitiesResponse {
  providers: ProviderCapability[]; workTypes?: string[]; taxonomyVersion?: string;
}
export interface CatalogResponse {
  snapshot: string; revision?: string; count: number; providerCounts?: Record<string, number>;
  artworks?: Artwork[]; keys?: string[]; artists?: Record<string, string>; warnings?: string[]; generatedAt?: string;
}
export interface PreviewResponse {
  count: number; samples: Artwork[]; providerCounts?: Record<string, number>; warnings?: string[];
}
export interface RotationState {
  version: 1; filterFingerprint: string; catalogSnapshot: string; queue: string[]; cursor: number;
  lastDisplayed?: string; nextChangeAt: number; quarantined: string[];
  seen?: string[]; blocked?: string[];
}
export interface ResourceError { status?: number; message: string; }
