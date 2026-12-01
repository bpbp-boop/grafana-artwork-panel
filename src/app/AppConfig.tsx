import React, { useState } from 'react';
import type { AppRootProps } from '@grafana/data';
import { getBackendSrv } from '@grafana/runtime';
import { Alert, Button, Field, Input, Stack, Text } from '@grafana/ui';
import { DEFAULT_PROVIDERS } from '../panel/options';
import { grafanaApiPath } from '../panel/urls';

export interface ArtworkAppOptions {
  [key: string]: unknown;
  enabledProviders?: string[];
  imageCacheMiB?: number;
}

const APP_ID = 'boden-artwork-app';
const names: Record<string, string> = {
  cleveland: 'Cleveland Museum of Art', smk: 'SMK — National Gallery of Denmark', artic: 'Art Institute of Chicago',
  met: 'The Metropolitan Museum of Art', vam: 'Victoria and Albert Museum',
};
type SaveState = 'idle' | 'saving' | 'saved' | 'error';

export function AppConfig({ meta }: AppRootProps<ArtworkAppOptions>) {
  const initial = meta.jsonData ?? {};
  const [providers, setProviders] = useState((initial.enabledProviders as string[] | undefined) ?? DEFAULT_PROVIDERS);
  const [cacheLimit, setCacheLimit] = useState((initial.imageCacheMiB as number | undefined) ?? 256);
  const [saveState, setSaveState] = useState<SaveState>('idle');
  const [saveMessage, setSaveMessage] = useState('');

  async function saveSettings(): Promise<void> {
    const validProviders = providers.filter((provider) => DEFAULT_PROVIDERS.includes(provider));
    const validCache = Math.round(cacheLimit);
    if (validProviders.length === 0) {
      setSaveState('error');
      setSaveMessage('Select at least one built-in provider.');
      return;
    }
    if (!Number.isFinite(validCache) || validCache < 16 || validCache > 2048) {
      setSaveState('error');
      setSaveMessage('Image cache must be between 16 and 2048 MiB.');
      return;
    }
    setSaveState('saving');
    setSaveMessage('');
    try {
      await getBackendSrv().post(grafanaApiPath(`api/plugins/${APP_ID}/settings`), {
        enabled: true,
        jsonData: { enabledProviders: validProviders, imageCacheMiB: validCache },
      });
      setProviders(validProviders);
      setCacheLimit(validCache);
      setSaveState('saved');
      setSaveMessage('Settings saved.');
    } catch (error) {
      setSaveState('error');
      setSaveMessage((error as { message?: string }).message ?? 'Settings could not be saved.');
    }
  }

  return (
    <Stack direction="column" gap={2}>
      <Text element="h2">Artwork app configuration</Text>
      <Alert severity="info" title="Internal unsigned distribution">The five built-in providers work without credentials.</Alert>
      <Field label="Enabled providers" description="Comma-separated provider IDs; panels can further limit this list.">
        <Input value={providers.join(', ')} onChange={(event) => setProviders(event.currentTarget.value.split(',').map((item) => item.trim()).filter(Boolean))} aria-label="Enabled providers" />
      </Field>
      <Text color="secondary">{providers.map((provider) => names[provider] ?? provider).join(', ')}</Text>
      <Field label="Image cache limit (MiB)"><Input type="number" min={16} max={2048} value={cacheLimit} onChange={(event) => setCacheLimit(Number(event.currentTarget.value))} /></Field>
      <Stack direction="row" gap={2} alignItems="center">
        <Button onClick={() => void saveSettings()} disabled={saveState === 'saving'}>Save settings</Button>
        {saveMessage && <Text color={saveState === 'error' ? 'error' : 'success'} role="status">{saveMessage}</Text>}
      </Stack>
      <Text color="secondary">Settings are sent through Grafana&apos;s authenticated plugin settings API. The panel remains datasource-free.</Text>
    </Stack>
  );
}
