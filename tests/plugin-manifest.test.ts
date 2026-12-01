import appManifest from '../src/plugin.json';
import panelManifest from '../src/panel/plugin.json';

describe('plugin manifests', () => {
  it('keeps the bundled panel manifest and module layout aligned', () => {
    expect(appManifest.includes).toContainEqual({
      type: 'panel',
      name: 'Artwork',
      path: 'panel/plugin.json',
    });
    expect(panelManifest).toMatchObject({
      id: 'boden-artwork-panel',
      type: 'panel',
      skipDataQuery: true,
    });
    expect(panelManifest).not.toHaveProperty('module');
  });
});
