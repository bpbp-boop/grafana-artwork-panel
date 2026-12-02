import { defaultOptions, durationSeconds, filterPayload, migrateOptions } from '../src/panel/options';

describe('panel options', () => {
  it('migrates legacy interval and list text without weakening defaults', () => {
    const options = migrateOptions({ duration: 60, showMuseum: true, interval: 2, showMuseumName: false, filter: { includeTags: 'ship, harbour', providers: [] } } as never);
    expect(options.duration).toBe(10);
    expect(options.filter.includeTags).toEqual(['ship', 'harbour']);
    expect(options.filter.providers).toEqual(defaultOptions.filter.providers);
    expect(options.filter.publicDomainOnly).toBe(true);
    expect(options.showMuseum).toBe(false);
  });

  it('converts all filter controls to the backend contract', () => {
    const options = migrateOptions({ filter: { yearMin: -100, yearMax: 1900, dateMatch: 'contained', unknownDates: 'exclude', orientation: 'portrait' } } as never);
    const payload = filterPayload(options);
    expect(payload).toMatchObject({ yearMin: -100, yearMax: 1900, dateMode: 'contained', includeUnknownDates: false, orientations: ['portrait'], catalogLimit: 5000 });
  });
  it('emits backend-decodable provider weight objects for defaults and custom weights', () => {
    expect(filterPayload(defaultOptions).providerWeights).toEqual({});
    const options = migrateOptions({ providerWeights: 'met=2,smk=0.5' } as never);
    expect(filterPayload(options).providerWeights).toEqual({ met: 2, smk: 0.5 });
  });

  it('converts hours and minutes and enforces the ten second floor', () => {
    expect(durationSeconds({ duration: 2, durationUnit: 'minutes' })).toBe(120);
    expect(durationSeconds({ duration: 1, durationUnit: 'hours' })).toBe(3600);
    expect(durationSeconds({ duration: 1, durationUnit: 'seconds' })).toBe(10);
  });

  it('applies curated presets and auto-matches panel orientation without mutating custom filters', () => {
    const classic = migrateOptions({ preset: 'classic-views' } as never);
    const widePayload = filterPayload(classic, { width: 1200, height: 600 });
    expect(widePayload).toMatchObject({
      workTypes: ['painting'],
      yearMax: 1950,
      excludePortraits: true,
      excludeReligious: true,
      orientations: ['landscape'],
    });
    const tallPayload = filterPayload(classic, { width: 500, height: 900 });
    expect(tallPayload.orientations).toEqual(['portrait']);

    const portraits = migrateOptions({ preset: 'portraits-figures' } as never);
    expect(filterPayload(portraits)).toMatchObject({
      workTypes: ['painting'],
      subjects: ['portrait'],
      excludePortraits: false,
    });
  });
});
