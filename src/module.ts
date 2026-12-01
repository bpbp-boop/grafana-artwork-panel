import { AppPlugin } from '@grafana/data';
import { AppConfig, type ArtworkAppOptions } from './app/AppConfig';

export const plugin = new AppPlugin<ArtworkAppOptions>().setRootPage(AppConfig);
