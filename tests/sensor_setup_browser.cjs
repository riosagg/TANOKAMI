// Playwright smoke: node tests/sensor_setup_browser.cjs [URL of sensor-setup.html]
// Set CHROME_PATH to use an installed Chromium browser.
const assert = require('node:assert/strict');
const fs = require('node:fs');
const path = require('node:path');
const {pathToFileURL} = require('node:url');
const {chromium} = require('../webflash/node_modules/playwright-core');

const root = path.resolve(__dirname, '..');
const readJSON = file => JSON.parse(fs.readFileSync(path.join(root, 'go/internal/config', file), 'utf8'));
const models = readJSON('sensor_models.json').models;
const metrics = new Map(readJSON('agriculture.json').flatMap(g => g.types.map(([key, name, unit]) => [key, {name, unit}])));
const guide = new URL(process.argv[2] || pathToFileURL(path.join(root, 'mockup/sensor-setup.html')));
const sensorPage = new URL(guide.searchParams.get('theme') === 'dark' ? 'sensors-dark.html' : 'sensors.html', guide);
const ids = models.map(m => m.id);
const cardIds = page => page.locator('#modelList [data-model]').evaluateAll(cards => cards.map(card => card.dataset.model));

async function verify(page) {
  const errors = [];
  page.on('pageerror', error => errors.push(error.message));
  await page.route('**/api/**', route => {
    if (route.request().method() === 'GET') return route.continue();
    errors.push('Unexpected write to receiver: ' + route.request().method());
    return route.abort();
  });
  await page.goto(sensorPage.href);
  const guideFromDashboard = await page.locator('#setupGuide').getAttribute('href');
  const selectedOnDashboard = new URLSearchParams(new URL(guideFromDashboard, sensorPage).hash.slice(1)).get('node');
  await page.locator('#addSensor').click();
  await page.locator('#byModel').click();
  assert.deepEqual(await page.locator('#modelChoice option').evaluateAll(options => options.map(o => o.value)), ids);
  await page.locator('#modelSearch').fill('明るさ');
  assert.equal(await page.locator('#modelChoice').inputValue(), 'bh1750');
  await page.goto(guide.href);
  assert.deepEqual(await cardIds(page), ids);

  const search = page.locator('#modelSearch'), group = page.locator('#modelGroup');
  await search.fill('ＤＳ１８Ｂ２０');
  assert.deepEqual(await cardIds(page), ['ds18-water', 'ds18-grain']);
  await page.getByRole('status').filter({hasText: models.length + '件中2件'}).waitFor();
  await group.selectOption(models.find(m => m.id === 'ds18-water').group);
  assert.deepEqual(await cardIds(page), ['ds18-water']);
  await search.fill('SHT31');
  assert.ok(await page.locator('#searchEmpty').isVisible());
  await group.selectOption('');
  assert.deepEqual(await cardIds(page), ['sht3x']);
  await search.fill('');

  const seen = new Set();
  for (const model of models) {
    await page.locator('[data-model="' + model.id + '"]').click();
    assert.equal(await page.locator('#wireModel').innerText(), model.name);
    assert.equal(await page.locator('#wireEquipment').innerText(), model.wiring);
    assert.ok(await page.locator('#wiringRows .wire-row').count() > 0, model.id);
    assert.equal(await page.locator('#wireSource').isVisible(), model.source.startsWith('https://'));
    if (model.source.startsWith('https://')) assert.equal(await page.locator('#wireSource').getAttribute('href'), model.source);
    for (const param of model.params) assert.ok((await page.locator('#wireParams').innerText()).includes(param.label));

    await page.locator('#startCheck').click();
    assert.equal(await page.locator('#receipt').getAttribute('data-state'), 'waiting');
    assert.deepEqual(await page.locator('#metricChoice option').evaluateAll(options => options.map(o => o.value)), model.metrics);
    await page.locator('#sampleNext').click();
    for (const key of model.metrics) {
      if (model.metrics.length > 1) await page.locator('#metricChoice').selectOption(key);
      const value = await page.locator('#sampleValue').innerText();
      assert.ok(value && Number.isFinite(Number(value.replaceAll(',', ''))), model.id + ' / ' + key);
      assert.equal(await page.locator('#sampleUnit').innerText(), metrics.get(key).unit);
      assert.ok((await page.locator('#metricHeading').innerText()).includes(metrics.get(key).name));
      assert.equal(await page.locator('#plotArea .sample-dot').count(), 1);
      seen.add(key);
    }
    if (model.id === 'bh1750') {
      await page.locator('#sampleNext').click();
      await page.locator('#sampleNext').click();
      assert.equal(await page.locator('#sampleValue').innerText(), '0');
    }
    await page.locator('.troubleshooting summary').click();
    await page.locator('[data-scenario="missing"]').click();
    const points = await page.locator('#plotArea .sample-dot').count();
    assert.equal(points, model.id === 'bh1750' ? 3 : 1);
    assert.equal(await page.locator('#sampleRows tr').first().locator('td').last().innerText(), '欠測');
    if (model.metrics.length > 1) {
      await page.locator('#metricChoice').selectOption(model.metrics[0]);
      assert.equal(await page.locator('#receipt').getAttribute('data-state'), 'missing');
      assert.equal(await page.locator('#plotArea .sample-dot').count(), points);
    }
    await page.locator('#restart').click();
  }
  assert.deepEqual(seen, new Set(metrics.keys()));
  await page.goto(new URL(guideFromDashboard, sensorPage).href);
  await page.locator('[data-model="mb7040-tank"]').click();
  await page.locator('#registerModel').click();
  const dialog = page.locator('#modelDialog');
  await dialog.waitFor({state: 'visible'});
  assert.equal(await dialog.locator('#modelChoice').inputValue(), 'mb7040-tank');
  if (selectedOnDashboard) assert.equal(await dialog.locator('#modelTarget').inputValue(), selectedOnDashboard);
  await dialog.locator('#modelParam0').fill('100');
  await dialog.locator('#modelParam1').fill('90');
  await dialog.locator('#modelSearch').fill('MB7040 水位');
  assert.equal(await dialog.locator('#modelParam0').inputValue(), '100');
  assert.equal(await dialog.locator('#modelParam1').inputValue(), '90');
  if (await dialog.locator('#modelSave').isEnabled()) {
    await dialog.locator('#modelSave').click();
    assert.ok(await dialog.isVisible());
    assert.ok(await dialog.locator('#modelParam1').evaluate(input => input.validity.customError));
  }
  assert.deepEqual(errors, []);
  console.log(models.length + ' selectable profiles match the guide and picker, ' + seen.size + ' measurement previews verified.');
}

(async () => {
  const browser = await chromium.launch({executablePath: process.env.CHROME_PATH || undefined});
  try { await verify(await browser.newPage({locale:'ja-JP'})); }
  finally { await browser.close(); }
})().catch(error => { console.error(error); process.exitCode = 1; });
