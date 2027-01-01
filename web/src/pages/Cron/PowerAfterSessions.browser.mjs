// Standalone regression: install Playwright and Chromium in the test environment,
// then run node --test src/pages/Cron/PowerAfterSessions.browser.mjs from web/.
// The isolated page has no credentials and every power request is intercepted.
import { createRequire } from 'node:module';
import { test } from 'node:test';
import assert from 'node:assert/strict';
import { createServer } from 'vite';
const { chromium } = createRequire(import.meta.url)('playwright');

test('a WebView without native confirm can review, arm and cancel a plan', async t => {
  const server = await createServer({
    server: { host: '127.0.0.1', port: 0, proxy: {}, hmr: false },
    plugins: [{
      name: 'isolated-power-test',
      configureServer(dev) {
        dev.middlewares.use('/power-test', async (_req, res) => {
          res.setHeader('Content-Type', 'text/html');
          res.end(await dev.transformIndexHtml('/power-test', `<html><head></head><body><div id="root"></div>
          <script type="module">
            import React from 'react';
            import { createRoot } from 'react-dom/client';
            import i18n from '/src/i18n/index.ts';
            import { PowerAfterSessions } from '/src/pages/Cron/PowerAfterSessions.tsx';
            window.confirm = () => false;
            await i18n.changeLanguage('zh');
            createRoot(document.getElementById('root')).render(React.createElement(PowerAfterSessions));
          </script></body></html>`));
        });
      },
    }],
  });
  t.after(() => server.close());
  await server.listen();
  const browser = await chromium.launch({ executablePath: process.env.PLAYWRIGHT_CHROMIUM_EXECUTABLE });
  t.after(() => browser.close());
  const page = await browser.newPage({ viewport: { width: 390, height: 800 }, hasTouch: true });
  page.setDefaultTimeout(25000);
  page.on('pageerror', e => t.diagnostic(e.message));
  const writes = [];
  let state = { phase: 'off', actions: ['sleep'], action: '', delay: 0, remaining: 0 };
  await page.route('**/api/v1/**', async route => {
    const req = route.request();
    if (!req.url().endsWith('/api/v1/power')) return route.abort();
    if (req.method() === 'POST') {
      const body = req.postDataJSON();
      writes.push(body);
      if (writes.length === 3) return route.fulfill({ status: 503, json: { ok: false } });
      state = { ...state, ...body, phase: body.action === 'cancel' ? 'off' : 'waiting' };
    }
    return route.fulfill({ json: { ok: true, data: state } });
  });
  await page.goto(server.resolvedUrls.local[0] + 'power-test', { waitUntil: 'domcontentloaded' });
  const tap = text => page.getByRole('button', { name: text, exact: true }).tap();
  await tap('启用一次');
  await page.getByRole('alertdialog').waitFor();
  await tap('取消');
  assert.equal(writes.length, 0);
  await tap('启用一次');
  await tap('确认');
  await page.getByText('已启用，等待检测到运行中的任务').waitFor();
  assert.deepEqual(writes, [{ action: 'sleep', delay: 300, confirm: true }]);
  await tap('取消计划');
  await page.getByText('未启用').waitFor();
  assert.equal(writes[1].action, 'cancel');
  await tap('启用一次');
  await tap('确认');
  await page.getByRole('alert').waitFor();
  assert.equal(writes.length, 3);
});
