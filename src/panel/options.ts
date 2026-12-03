import type { ArtworkFilter, ArtworkPanelOptions, CuratedPreset, Orientation, ProviderWeight } from './types';

export const OPTION_SCHEMA_VERSION = 2;
export const DEFAULT_PROVIDERS = [
  'cleveland',
  'smk',
  'artic',
  'met',
  'vam',
  'aus-heritage',
  'nga',
  'wikimedia-classics',
];
export const PROVIDER_LABELS: Record<string, string> = {
  cleveland: 'Cleveland Museum of Art',
  smk: 'SMK — National Gallery of Denmark',
  artic: 'Art Institute of Chicago',
  met: 'The Metropolitan Museum of Art',
  vam: 'Victoria and Albert Museum',
  'aus-heritage': 'Australian Libraries & Galleries',
  nga: 'National Gallery of Art, Washington',
  'wikimedia-classics': 'Classic Museums (Wikimedia Commons)',
};
export const CATALOG_LIMIT = 5000;
export const MIN_DURATION_SECONDS = 10;

export interface PresetDefinition {
  id: CuratedPreset;
  label: string;
  description: string;
  filter?: Partial<ArtworkFilter>;
}

export const CURATED_PRESETS: PresetDefinition[] = [
  {
    id: 'custom',
    label: 'Custom (use filters below)',
    description: 'Use the individual provider, subject, date, and exclusion controls below.',
  },
  {
    id: 'classic-views',
    label: 'Classic Landscapes, Towns & Ships (pre-1950)',
    description: 'Pre-1950 European, British, Australian, and American paintings of landscapes, cities, towns, harbours, and ships; excludes portraits and religious works.',
    filter: {
      workTypes: ['painting'],
      yearMax: 1950,
      unknownDates: 'include',
      subjects: ['landscape', 'maritime', 'vessel', 'harbour', 'settlement', 'architecture'],
      excludePortraits: true,
      excludeReligious: true,
      artistRegions: ['europe', 'north-america', 'oceania'],
      orientation: 'auto',
      includeIncomplete: true,
    },
  },
  {
    id: 'historic-australia',
    label: 'Historic Australia (Libraries & Galleries)',
    description: 'Pre-1950 Australian landscapes, towns, harbours, ships, and colonial scenes from Australian State Libraries, NLA, and galleries.',
    filter: {
      providers: ['aus-heritage'],
      yearMax: 1955,
      unknownDates: 'include',
      subjects: ['landscape', 'maritime', 'vessel', 'harbour', 'settlement', 'architecture', 'historical'],
      excludePortraits: true,
      orientation: 'auto',
      includeIncomplete: true,
    },
  },
  {
    id: 'maritime-ships',
    label: 'Tall Ships, Harbours & Seascapes',
    description: 'Pre-1950 paintings of sailing ships, harbours, ports, coastlines, and dramatic seascapes.',
    filter: {
      workTypes: ['painting'],
      yearMax: 1950,
      unknownDates: 'include',
      subjects: ['maritime', 'vessel', 'harbour'],
      excludePortraits: true,
      excludeReligious: true,
      orientation: 'auto',
      includeIncomplete: true,
    },
  },
  {
    id: 'portraits-figures',
    label: 'Classic Portraits & Figures',
    description: 'Historical portrait paintings across museum collections.',
    filter: {
      workTypes: ['painting'],
      subjects: ['portrait'],
      excludePortraits: false,
      excludeReligious: false,
      orientation: 'any',
    },
  },
  {
    id: 'still-life-botanical',
    label: 'Still Life, Flowers & Animals',
    description: 'Still-life, floral, botanical, and wildlife paintings and drawings.',
    filter: {
      workTypes: ['painting', 'drawing'],
      subjects: ['still-life', 'animal'],
      excludePortraits: true,
      orientation: 'any',
    },
  },
  {
    id: 'open-gallery',
    label: 'Open Gallery (Everything)',
    description: 'All eras, genres, subjects, and work types across selected providers.',
    filter: {
      workTypes: [],
      subjects: [],
      includeTags: [],
      excludeTags: [],
      excludePortraits: false,
      excludeReligious: false,
      artistCountries: [],
      artistRegions: [],
      yearMin: undefined,
      yearMax: undefined,
      orientation: 'any',
    },
  },
];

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
  excludePortraits: false,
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
  preset: 'custom',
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

const durationUnitFactor = (unit: ArtworkPanelOptions['durationUnit']): number =>
  unit === 'hours' ? 3600 : unit === 'minutes' ? 60 : 1;

const clampDuration = (duration: unknown, unit: ArtworkPanelOptions['durationUnit']): number => {
  const value = typeof duration === 'number' && Number.isFinite(duration) ? duration : defaultOptions.duration;
  if (value * durationUnitFactor(unit) >= MIN_DURATION_SECONDS) {
    return value;
  }
  return unit === 'seconds' ? MIN_DURATION_SECONDS : 1;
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

const validPreset = (value: unknown): CuratedPreset => {
  if (typeof value === 'string' && CURATED_PRESETS.some((preset) => preset.id === value)) {
    return value as CuratedPreset;
  }
  return 'custom';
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
    excludePortraits: Boolean(old.excludePortraits),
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
  const durationUnit: ArtworkPanelOptions['durationUnit'] =
    legacy.durationUnit === 'minutes' || legacy.durationUnit === 'hours' ? legacy.durationUnit : 'seconds';
  const hasLegacyInterval = typeof legacy.interval === 'number';
  return {
    ...defaultOptions,
    ...normalized,
    preset: validPreset(legacy.preset),
    duration: clampDuration(hasLegacyInterval ? legacy.interval : legacy.duration, hasLegacyInterval ? 'seconds' : durationUnit),
    durationUnit: hasLegacyInterval ? 'seconds' : durationUnit,
    transition: legacy.transition === 'none' ? 'none' : 'crossfade',
    fit: legacy.fit === 'cover' || legacy.fit === 'natural' ? legacy.fit : 'contain',
    showMuseum: typeof legacy.showMuseumName === 'boolean' ? legacy.showMuseumName : typeof legacy.showMuseum === 'boolean' ? legacy.showMuseum : true,
    providerWeights: weights,
    filter: migrateFilter(legacy.filter),
    schemaVersion: OPTION_SCHEMA_VERSION,
  };
}

export function durationSeconds(options: Pick<ArtworkPanelOptions, 'duration' | 'durationUnit'>): number {
  return Math.max(MIN_DURATION_SECONDS, options.duration * durationUnitFactor(options.durationUnit));
}

export function panelOrientation(width: number, height: number): Orientation {
  if (width <= 0 || height <= 0) {return 'any';}
  if (width >= height * 1.15) {return 'landscape';}
  if (height >= width * 1.15) {return 'portrait';}
  return 'any';
}

export function resolveEffectiveFilter(
  options: ArtworkPanelOptions,
  panelSize?: { width: number; height: number }
): ArtworkFilter {
  const base = options.filter;
  const preset = options.preset && options.preset !== 'custom'
    ? CURATED_PRESETS.find((item) => item.id === options.preset)
    : undefined;

  const merged: ArtworkFilter = preset?.filter
    ? {
      ...base,
      ...preset.filter,
      // Respect explicit provider subset if user narrowed providers, unless the preset targets specific regional packs.
      providers: preset.filter.providers ?? base.providers,
      excludeTags: [...new Set([...(preset.filter.excludeTags ?? []), ...base.excludeTags])],
    }
    : { ...base };

  if (merged.orientation === 'auto') {
    merged.orientation = panelSize ? panelOrientation(panelSize.width, panelSize.height) : 'any';
  }
  return merged;
}

export function filterPayload(
  options: ArtworkPanelOptions,
  panelSize?: { width: number; height: number }
): Record<string, unknown> {
  const filter = resolveEffectiveFilter(options, panelSize);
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
    excludePortraits: Boolean(filter.excludePortraits),
    artistInclude: filter.artistsInclude,
    artistExclude: filter.artistsExclude,
    artistCountries: filter.artistCountries,
    artistRegions: filter.artistRegions,
    publicDomainOnly: filter.publicDomainOnly,
    orientations: filter.orientation === 'any' || filter.orientation === 'auto' ? [] : [filter.orientation],
    minImageWidth: filter.minWidth,
    minImageHeight: filter.minHeight,
    includeIncomplete: filter.includeIncomplete,
    weighting: options.weightMode === 'provider' ? 'equalProvider' : options.weightMode === 'custom' ? 'custom' : 'equalArtwork',
    providerWeights: Object.fromEntries(options.providerWeights.map(({ provider, weight }) => [provider, weight])),
    catalogLimit: CATALOG_LIMIT,
  };
}
