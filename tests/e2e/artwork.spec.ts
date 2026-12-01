import { test, expect } from '@playwright/test';

const user = process.env.GRAFANA_USER ?? 'admin';
const password = process.env.GRAFANA_PASSWORD ?? 'admin';

test.beforeEach(async ({ page }) => {
  const response = await page.request.post(`${process.env.GRAFANA_URL ?? ''}/login`, { data: { user, password } });
  expect(response.ok()).toBeTruthy();
  await page.goto('/dashboard/new');

  const updatePassword = page.getByRole('heading', { name: /update your password/i });
  await updatePassword.waitFor({ state: 'visible', timeout: 5000 }).catch(() => undefined);
  if (await updatePassword.isVisible().catch(() => false)) {
    await page.getByRole('button', { name: /^skip$/i }).click({ force: true });
    await expect(page).not.toHaveURL(/\/login/);
  }
});
async function selectArtworkVisualization(page: import('@playwright/test').Page) {
  const legacyAdd = page.getByRole('button', { name: /add visualization|add panel/i }).first();
  if (await legacyAdd.isVisible().catch(() => false)) {
    await legacyAdd.click();
    const dataSourceDialog = page.getByRole('dialog', { name: /select data source/i });
    if (await dataSourceDialog.isVisible().catch(() => false)) {
      await dataSourceDialog.getByRole('button', { name: /close/i }).click();
      await expect(dataSourceDialog).toBeHidden({ timeout: 5000 }).catch(() => undefined);
      await page.waitForTimeout(500);
    }
    const legacyPicker = page.getByRole('button', { name: /change visualization/i });
    if (await legacyPicker.isVisible().catch(() => false)) {
      await legacyPicker.click();
    }
  } else {
    await page.getByRole('button', { name: 'Panel', exact: true }).click();
    await page.getByRole('button', { name: /configure visualization/i }).click();
    await page.getByText('All visualizations', { exact: true }).click();
  }
  await page.getByText('Artwork', { exact: true }).first().click();
}


test('app backend health works through the Grafana subpath', async ({ page, baseURL }) => {
  const response = await page.request.get(`${baseURL}/api/plugins/boden-artwork-app/resources/health`);
  expect(response.ok()).toBeTruthy();
  const body = await response.json() as { status?: string };
  expect(body.status).toMatch(/ok|degraded/);
});

test('adds Artwork without selecting a datasource and shows editor controls', async ({ page }) => {
  await selectArtworkVisualization(page);
  await expect(page.getByText(/Providers/i)).toBeVisible();
  await expect(page.getByText(/Display duration/i)).toBeVisible();
  await expect(page.getByText(/Public-domain\/open-access only/i)).toBeVisible();
  await expect(page.getByRole('region', { name: /new panel|artwork/i })).toBeVisible({ timeout: 30_000 });
});

test('dashboard refresh does not reset the artwork panel timer', async ({ page }) => {
  await selectArtworkVisualization(page);
  const artwork = page.getByRole('region', { name: /new panel|artwork/i });
  await expect(artwork).toBeVisible({ timeout: 30_000 });
  const duration = page.getByRole('spinbutton', { name: /display duration/i });
  const durationBeforeReload = await duration.inputValue();
  await page.getByRole('button', { name: /save dashboard|^save$/i }).first().click();
  const saveDialog = page.getByRole('dialog', { name: /save dashboard/i });
  await expect(saveDialog).toBeVisible();
  await saveDialog.getByRole('textbox').first().fill(`Artwork E2E ${Date.now()}`);
  await saveDialog.getByRole('button', { name: /^save$/i }).click();
  await expect(page).toHaveURL(/\/d\//);
  await page.reload();
  const reloadedArtwork = page.getByRole('region', { name: /new panel|artwork/i });
  await expect(reloadedArtwork).toBeVisible({ timeout: 30_000 });
  await expect(page.getByRole('spinbutton', { name: /display duration/i })).toHaveValue(durationBeforeReload);
});

test('rotates to the next artwork after the configured duration', async ({ page }) => {
  test.setTimeout(100_000);
  const imageBody = Buffer.from('iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mNk+A8AAQUBAScY42YAAAAASUVORK5CYII=', 'base64');
  const artwork = (id: string, title: string) => ({
    key: `met:${id}`,
    provider: 'met',
    providerId: id,
    title,
    artistCountries: [],
    artistRegions: [],
    workTypes: ['painting'],
    media: ['oil'],
    subjects: ['landscape'],
    rawTags: [],
    places: [],
    styles: [],
    publicDomain: true,
    sourceUrl: `https://example.test/${id}`,
    attribution: 'Metropolitan Museum of Art',
    image: { kind: 'direct', providerAssetId: id },
  });
  await page.route('**/grafana/api/plugins/boden-artwork-app/resources/**', async (route) => {
    const request = route.request();
    const path = new URL(request.url()).pathname;
    if (path.endsWith('/health')) {
      await route.fulfill({ json: { status: 'ok', providers: [] } });
      return;
    }
    if (path.endsWith('/capabilities')) {
      await route.fulfill({ json: { providers: [{ id: 'met', name: 'The Metropolitan Museum of Art', enabled: true }] } });
      return;
    }
    if (path.endsWith('/catalogs/preview') && request.method() === 'POST') {
      await route.fulfill({ json: { count: 2, samples: [artwork('1', 'First work'), artwork('2', 'Second work')] } });
      return;
    }
    if (path.endsWith('/catalogs') && request.method() === 'POST') {
      await route.fulfill({ status: 201, json: { snapshot: 'rotation-snapshot', count: 2, keys: ['met:1', 'met:2'], artworks: [artwork('1', 'First work'), artwork('2', 'Second work')] } });
      return;
    }
    if (path.includes('/images/')) {
      await route.fulfill({ contentType: 'image/png', body: imageBody });
      return;
    }
    await route.continue();
  });

  await selectArtworkVisualization(page);
  const artworkRegion = page.getByRole('region', { name: /new panel|artwork/i });
  const image = artworkRegion.locator('img').first();
  await expect(image).toHaveAttribute('alt', /First work|Second work/, { timeout: 30_000 });
  const currentTitle = await image.getAttribute('alt');
  await page.waitForTimeout(65_000);
  await expect.poll(() => image.getAttribute('alt'), { timeout: 5_000 }).not.toBe(currentTitle);
});

test('migrates a legacy options dashboard and saves it without a datasource', async ({ page, baseURL }) => {
  const imageBody = Buffer.from('iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mNk+A8AAQUBAScY42YAAAAASUVORK5CYII=', 'base64');
  const artwork = (id: string, title: string) => ({
    key: `met:${id}`,
    provider: 'met',
    providerId: id,
    title,
    artistCountries: [],
    artistRegions: [],
    workTypes: ['painting'],
    media: ['oil'],
    subjects: ['landscape'],
    rawTags: [],
    places: [],
    styles: [],
    publicDomain: true,
    sourceUrl: `https://example.test/${id}`,
    attribution: 'Open collection attribution',
    image: { kind: 'direct', providerAssetId: id },
  });
  await page.route('**/grafana/api/plugins/boden-artwork-app/resources/**', async (route) => {
    const request = route.request();
    const path = new URL(request.url()).pathname;
    if (path.endsWith('/health')) {
      await route.fulfill({ json: { status: 'ok', providers: [] } });
      return;
    }
    if (path.endsWith('/capabilities')) {
      await route.fulfill({ json: { providers: [{ id: 'met', name: 'The Metropolitan Museum of Art', enabled: true }] } });
      return;
    }
    if (path.endsWith('/catalogs/preview') && request.method() === 'POST') {
      await route.fulfill({ json: { count: 2, samples: [artwork('1', 'First work'), artwork('2', 'Second work')] } });
      return;
    }
    if (path.endsWith('/catalogs') && request.method() === 'POST') {
      await route.fulfill({ status: 201, json: { snapshot: 'legacy-upgrade-snapshot', count: 2, keys: ['met:1', 'met:2'], artworks: [artwork('1', 'First work'), artwork('2', 'Second work')] } });
      return;
    }
    if (path.includes('/images/')) {
      await route.fulfill({ contentType: 'image/png', body: imageBody });
      return;
    }
    await route.continue();
  });

  const uid = 'artwork-legacy-upgrade';
  const slug = 'artwork-legacy-options-upgrade';
  const provision = await page.request.post(`${baseURL}/api/dashboards/db`, {
    data: {
      dashboard: {
        uid,
        title: 'Artwork legacy options upgrade',
        schemaVersion: 39,
        version: 0,
        panels: [{
          id: 1,
          type: 'boden-artwork-panel',
          title: 'Legacy Artwork',
          gridPos: { h: 8, w: 12, x: 0, y: 0 },
          options: { interval: 15, showMuseumName: false },
          targets: [],
        }],
      },
      folderId: 0,
      overwrite: true,
    },
  });
  expect(provision.ok()).toBeTruthy();

  const viewUrl = `/d/${uid}/${slug}?orgId=1`;
  await page.goto(viewUrl);
  const artworkRegion = page.getByRole('region', { name: /legacy artwork artwork/i });
  await expect(artworkRegion).toBeVisible({ timeout: 30_000 });
  await expect(artworkRegion.locator('img').first()).toHaveAttribute('alt', /First work|Second work/, { timeout: 30_000 });
  await expect(artworkRegion.getByText('The Metropolitan Museum of Art', { exact: true })).toHaveCount(0);

  await page.goto(`${viewUrl}&editPanel=1`);
  await expect(page.getByRole('spinbutton', { name: /display duration/i })).toHaveValue('15');
  await page.getByRole('button', { name: /save dashboard|^save$/i }).first().click();
  const saveDialog = page.getByRole('dialog', { name: /save dashboard/i });
  await saveDialog.waitFor({ state: 'visible', timeout: 5000 }).catch(() => undefined);
  if (await saveDialog.isVisible().catch(() => false)) {
    await saveDialog.getByRole('button', { name: /^save$/i }).click();
  }
  await expect(page).toHaveURL(/\/d\//);

  const saved = await page.request.get(`${baseURL}/api/dashboards/uid/${uid}`);
  expect(saved.ok()).toBeTruthy();
  const savedPanel = ((await saved.json()) as { dashboard: { panels: Array<{ options: Record<string, unknown>; datasource?: unknown }> } }).dashboard.panels[0];
  expect(savedPanel.options.duration).toBe(15);
  expect(savedPanel.options.showMuseum).toBe(false);
  expect(savedPanel.options.schemaVersion).toBe(2);
  expect(savedPanel.options.interval).toBeUndefined();
  expect(savedPanel.options.showMuseumName).toBeUndefined();
  expect(savedPanel.datasource).toBeFalsy();

  await page.goto(viewUrl);
  await expect(page.getByRole('region', { name: /legacy artwork artwork/i }).locator('img').first()).toHaveAttribute('alt', /First work|Second work/, { timeout: 30_000 });
  await page.reload();
  const reloadedArtwork = page.getByRole('region', { name: /legacy artwork artwork/i });
  await expect(reloadedArtwork).toBeVisible({ timeout: 30_000 });
  await expect(reloadedArtwork.locator('img').first()).toHaveAttribute('alt', /First work|Second work/, { timeout: 30_000 });
  await expect(reloadedArtwork.getByText('The Metropolitan Museum of Art', { exact: true })).toHaveCount(0);
});
