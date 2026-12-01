import { PanelPlugin } from '@grafana/data';
import { ArtworkPanel } from './ArtworkPanel';
import { configurePanelOptions } from './editor';
import { defaultOptions, migrateOptions } from './options';
import type { ArtworkPanelOptions } from './types';

export const plugin = new PanelPlugin<ArtworkPanelOptions>(ArtworkPanel)
  .setDefaults(defaultOptions)
  .setPanelOptions(configurePanelOptions)
  .setMigrationHandler((panel) => migrateOptions(panel.options));

// This panel owns its catalog and never executes a Grafana datasource query.
(plugin as PanelPlugin<ArtworkPanelOptions> & { setNoQueries?: () => unknown }).setNoQueries?.();
