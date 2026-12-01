import type { ArtworkFilter, ArtworkPanelOptions, ProviderWeight } from './types';

export const OPTION_SCHEMA_VERSION = 2;
export const DEFAULT_PROVIDERS = ['cleveland', 'smk', 'artic', 'met', 'vam'];
export const CATALOG_LIMIT = 5000;
export const MIN_DURATION_SECONDS = 10;

export const defaultFilter: ArtworkFilter = {
  providers: DEFAULT_PROVIDERS,
  workTypes: [],
  dateMatch: 'overlap',
  unknownDates: 'include',
  subjects: [],
  includeTags: [],
  includeTagsMatch: 'any',
  excludeTags: [],
  excludeReligious: false,
  artistsInclude: [],
  artistsExclude: [],
  artistCountries: [],
  artistRegions: [],
  publicDomainOnly: true,
  orientation: 'any',
  minWidth: 0,
  minHeight: 0,
  includeIncomplete: false,
};

export const defaultOptions: ArtworkPanelOptions = {
  duration: 60,
  durationUnit: 'seconds',
  transition: 'crossfade',
  fit: 'contain',
  backgroundFill: true,
  backgroundColor: '#111217',
  pauseOnHover: false,
  showTitle: true,
  showArtist: true,
  showDate: true,
  showMuseum: true,
  showAttribution: true,
  metadataPlacement: 'bottom',
  contrast: 'auto',
  metadataBackground: true,
  clickable: true,
  tooltip: true,
  altText: '',
  weightMode: 'artwork',
  providerWeights: [],
  filter: defaultFilter,
  schemaVersion: OPTION_SCHEMA_VERSION,
};

const clampDuration = (duration: unknown): number => {
  const value = typeof duration === 'number' && Number.isFinite(duration) ? duration : defaultOptions.duration;
  return Math.max(MIN_DURATION_SECONDS, value);
};

const asStringArray = (value: unknown): string[] => {
  if (Array.isArray(value)) {return value.filter((item): item is string => typeof item === 'string');}
  if (typeof value === 'string') {return value.split(',').map((item) => item.trim()).filter(Boolean);}
  return [];
};

const asWeights = (value: unknown): ProviderWeight[] => {
  if (Array.isArray(value)) {
    return value.filter((weight): weight is ProviderWeight =>
      Boolean(weight) && typeof weight.provider === 'string' && typeof weight.weight === 'number' && weight.weight > 0);
  }
  if (typeof value !== 'string') {return [];}
  return value.split(',').flatMap((entry) => {
    const [provider, rawWeight] = entry.split('=').map((part) => part.trim());
    const weight = Number(rawWeight);
    return provider && Number.isFinite(weight) && weight > 0 ? [{ provider, weight }] : [];
  });
};

const migrateFilter = (input: Partial<ArtworkFilter> | undefined): ArtworkFilter => {
  const old = input ?? {};
  return {
    ...defaultFilter,
    ...old,
    providers: asStringArray(old.providers).length ? asStringArray(old.providers) : DEFAULT_PROVIDERS,
    workTypes: asStringArray(old.workTypes),
    subjects: asStringArray(old.subjects),
    includeTags: asStringArray(old.includeTags),
    excludeTags: asStringArray(old.excludeTags),
    artistsInclude: asStringArray(old.artistsInclude),
    artistsExclude: asStringArray(old.artistsExclude),
    artistCountries: asStringArray(old.artistCountries),
    artistRegions: asStringArray(old.artistRegions),
    minWidth: typeof old.minWidth === 'number' ? Math.max(0, old.minWidth) : 0,
    minHeight: typeof old.minHeight === 'number' ? Math.max(0, old.minHeight) : 0,
  };
};

/** Keep panel options forwards-compatible while ensuring unsafe/old values cannot reach the backend. */
export function migrateOptions(input: Partial<ArtworkPanelOptions> | null | undefined): ArtworkPanelOptions {
  const old = input ?? {};
  const legacy = old as Partial<ArtworkPanelOptions> & { interval?: number; showMuseumName?: boolean };
  const normalized = { ...legacy };
  delete normalized.interval;
  delete normalized.showMuseumName;
  const weights = asWeights(legacy.providerWeights);
  return {
    ...defaultOptions,
    ...normalized,
    duration: clampDuration(typeof legacy.interval === 'number' ? legacy.interval : legacy.duration),
    durationUnit: legacy.durationUnit === 'minutes' || legacy.durationUnit === 'hours' ? legacy.durationUnit : 'seconds',
    transition: legacy.transition === 'none' ? 'none' : 'crossfade',
    fit: legacy.fit === 'cover' || legacy.fit === 'natural' ? legacy.fit : 'contain',
    showMuseum: typeof legacy.showMuseumName === 'boolean' ? legacy.showMuseumName : typeof legacy.showMuseum === 'boolean' ? legacy.showMuseum : true,
    providerWeights: weights,
    filter: migrateFilter(legacy.filter),
    schemaVersion: OPTION_SCHEMA_VERSION,
  };
}

export function durationSeconds(options: Pick<ArtworkPanelOptions, 'duration' | 'durationUnit'>): number {
  const factor = options.durationUnit === 'hours' ? 3600 : options.durationUnit === 'minutes' ? 60 : 1;
  return Math.max(MIN_DURATION_SECONDS, options.duration * factor);
}

export function filterPayload(options: ArtworkPanelOptions): Record<string, unknown> {
  const filter = options.filter;
  return {
    providers: filter.providers,
    workTypes: filter.workTypes,
    yearMin: filter.yearMin,
    yearMax: filter.yearMax,
    dateMode: filter.dateMatch === 'contained' ? 'contained' : 'overlaps',
    includeUnknownDates: filter.unknownDates === 'include',
    subjects: filter.subjects,
    includeTags: filter.includeTags,
    includeMatch: filter.includeTagsMatch,
    excludeTags: filter.excludeTags,
    excludeReligious: filter.excludeReligious,
    excludeMythological: filter.excludeReligious,
    artistInclude: filter.artistsInclude,
    artistExclude: filter.artistsExclude,
    artistCountries: filter.artistCountries,
    artistRegions: filter.artistRegions,
    publicDomainOnly: filter.publicDomainOnly,
    orientations: filter.orientation === 'any' ? [] : [filter.orientation],
    minImageWidth: filter.minWidth,
    minImageHeight: filter.minHeight,
    includeIncomplete: filter.includeIncomplete,
    weighting: options.weightMode === 'provider' ? 'equalProvider' : options.weightMode === 'custom' ? 'custom' : 'equalArtwork',
    providerWeights: Object.fromEntries(options.providerWeights.map(({ provider, weight }) => [provider, weight])),
    catalogLimit: CATALOG_LIMIT,
  };
}
