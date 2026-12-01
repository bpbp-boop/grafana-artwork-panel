import type { PanelOptionsEditorBuilder } from '@grafana/data';
import { defaultOptions, DEFAULT_PROVIDERS, MIN_DURATION_SECONDS, migrateOptions } from './options';
import { SUBJECT_PRESETS, WORK_TYPES } from './taxonomy';
import type { ArtworkPanelOptions } from './types';

const providerOptions = DEFAULT_PROVIDERS.map((value) => ({ value, label: value === 'artic' ? 'Art Institute of Chicago' : value === 'vam' ? 'Victoria and Albert Museum' : value === 'smk' ? 'SMK — National Gallery of Denmark' : value === 'met' ? 'The Metropolitan Museum of Art' : 'Cleveland Museum of Art' }));
const subjectOptions = SUBJECT_PRESETS.map((subject) => ({ value: subject.id, label: subject.label }));
const workTypeOptions = WORK_TYPES.map((value) => ({ value, label: value[0].toUpperCase() + value.slice(1) }));

export const configurePanelOptions = (builder: PanelOptionsEditorBuilder<ArtworkPanelOptions>): void => {
  builder
    .addNumberInput({ path: 'duration', name: 'Display duration', description: 'Minimum 10 seconds; dashboard refreshes do not restart this timer.', defaultValue: defaultOptions.duration, settings: { min: MIN_DURATION_SECONDS, step: 1 } })
    .addSelect({ path: 'durationUnit', name: 'Duration unit', defaultValue: defaultOptions.durationUnit, settings: { options: [{ value: 'seconds', label: 'Seconds' }, { value: 'minutes', label: 'Minutes' }, { value: 'hours', label: 'Hours' }] } })
    .addRadio({ path: 'transition', name: 'Transition', defaultValue: defaultOptions.transition, settings: { options: [{ value: 'none', label: 'None' }, { value: 'crossfade', label: 'Crossfade' }] } })
    .addSelect({ path: 'fit', name: 'Image fit', defaultValue: defaultOptions.fit, settings: { options: [{ value: 'contain', label: 'Contain' }, { value: 'cover', label: 'Cover' }, { value: 'natural', label: 'Natural size' }] } })
    .addBooleanSwitch({ path: 'backgroundFill', name: 'Background fill', defaultValue: defaultOptions.backgroundFill })
    .addColorPicker({ path: 'backgroundColor', name: 'Background color', defaultValue: defaultOptions.backgroundColor })
    .addBooleanSwitch({ path: 'pauseOnHover', name: 'Pause on hover', defaultValue: defaultOptions.pauseOnHover })
    .addBooleanSwitch({ path: 'showTitle', name: 'Show title', defaultValue: defaultOptions.showTitle })
    .addBooleanSwitch({ path: 'showArtist', name: 'Show artist', defaultValue: defaultOptions.showArtist })
    .addBooleanSwitch({ path: 'showDate', name: 'Show date', defaultValue: defaultOptions.showDate })
    .addBooleanSwitch({ path: 'showMuseum', name: 'Show museum', defaultValue: defaultOptions.showMuseum })
    .addBooleanSwitch({ path: 'showAttribution', name: 'Show attribution', defaultValue: defaultOptions.showAttribution })
    .addSelect({ path: 'metadataPlacement', name: 'Metadata placement', defaultValue: defaultOptions.metadataPlacement, settings: { options: [{ value: 'bottom', label: 'Below image' }, { value: 'top', label: 'Above image' }, { value: 'overlay', label: 'Overlay' }] } })
    .addSelect({ path: 'contrast', name: 'Metadata contrast', defaultValue: defaultOptions.contrast, settings: { options: [{ value: 'auto', label: 'Automatic' }, { value: 'light', label: 'Light' }, { value: 'dark', label: 'Dark' }] } })
    .addBooleanSwitch({ path: 'metadataBackground', name: 'Metadata background', defaultValue: defaultOptions.metadataBackground })
    .addBooleanSwitch({ path: 'clickable', name: 'Open museum page when clicked', defaultValue: defaultOptions.clickable })
    .addBooleanSwitch({ path: 'tooltip', name: 'Show title tooltip', defaultValue: defaultOptions.tooltip })
    .addTextInput({ path: 'altText', name: 'Accessible alternative text', description: 'Optional; otherwise title and provider metadata are used.', defaultValue: defaultOptions.altText });
  builder
    .addMultiSelect({ path: 'filter.providers', name: 'Providers', defaultValue: DEFAULT_PROVIDERS, settings: { options: providerOptions } as never })
    .addMultiSelect({ path: 'filter.workTypes', name: 'Work types', description: 'Provider metadata is best-effort.', defaultValue: [], settings: { options: workTypeOptions } as never })
    .addMultiSelect({ path: 'filter.subjects', name: 'Subject presets', defaultValue: [], settings: { options: subjectOptions } as never })
    .addTextInput({ path: 'filter.includeTags', name: 'Include tags', description: 'Comma-separated canonical or provider terms.', defaultValue: '' })
    .addSelect({ path: 'filter.includeTagsMatch', name: 'Included tags match', defaultValue: 'any', settings: { options: [{ value: 'any', label: 'Any' }, { value: 'all', label: 'All' }] } })
    .addTextInput({ path: 'filter.excludeTags', name: 'Exclude tags', description: 'Comma-separated tags; metadata-dependent exclusions are best-effort.', defaultValue: '' })
    .addBooleanSwitch({ path: 'filter.excludeReligious', name: 'Exclude religious, biblical, devotional, and mythological subjects', defaultValue: false })
    .addNumberInput({ path: 'filter.yearMin', name: 'Earliest year', description: 'Use negative values for BCE.', defaultValue: undefined, settings: { step: 1 } })
    .addNumberInput({ path: 'filter.yearMax', name: 'Latest year', description: 'Use negative values for BCE.', defaultValue: undefined, settings: { step: 1 } })
    .addSelect({ path: 'filter.dateMatch', name: 'Date range matching', defaultValue: 'overlap', settings: { options: [{ value: 'overlap', label: 'Date overlaps range' }, { value: 'contained', label: 'Date wholly contained' }] } })
    .addSelect({ path: 'filter.unknownDates', name: 'Unknown dates', defaultValue: 'include', settings: { options: [{ value: 'include', label: 'Include' }, { value: 'exclude', label: 'Exclude' }] } })
    .addTextInput({ path: 'filter.artistsInclude', name: 'Artists to include', description: 'Comma-separated names.', defaultValue: '' })
    .addTextInput({ path: 'filter.artistsExclude', name: 'Artists to exclude', description: 'Comma-separated names.', defaultValue: '' })
    .addTextInput({ path: 'filter.artistCountries', name: 'Artist countries', description: 'Comma-separated ISO alpha-2 codes, e.g. FR, US, GB.', defaultValue: '' })
    .addTextInput({ path: 'filter.artistRegions', name: 'Artist regions', description: 'Comma-separated regions.', defaultValue: '' })
    .addBooleanSwitch({ path: 'filter.publicDomainOnly', name: 'Public-domain/open-access only', defaultValue: true })
    .addSelect({ path: 'filter.orientation', name: 'Image orientation', defaultValue: 'any', settings: { options: [{ value: 'any', label: 'Any' }, { value: 'landscape', label: 'Landscape' }, { value: 'portrait', label: 'Portrait' }, { value: 'square', label: 'Square' }] } })
    .addNumberInput({ path: 'filter.minWidth', name: 'Minimum image width', defaultValue: 0, settings: { min: 0, step: 1 } })
    .addNumberInput({ path: 'filter.minHeight', name: 'Minimum image height', defaultValue: 0, settings: { min: 0, step: 1 } })
    .addBooleanSwitch({ path: 'filter.includeIncomplete', name: 'Include incomplete metadata', description: 'Exclusions based on missing metadata are best-effort.', defaultValue: false });

  builder
    .addSelect({ path: 'weightMode', name: 'Provider weighting', defaultValue: defaultOptions.weightMode, settings: { options: [{ value: 'artwork', label: 'Equal chance per artwork' }, { value: 'provider', label: 'Equal chance per provider' }, { value: 'custom', label: 'Custom provider weights' }] } })
    .addTextInput({ path: 'providerWeights', name: 'Custom provider weights', description: 'Comma-separated provider=weight values, e.g. met=2,smk=1.', defaultValue: '' });
}

export const panelOptionsMigration = (options: Partial<ArtworkPanelOptions>): ArtworkPanelOptions => migrateOptions(options);
