import assert from 'node:assert/strict';
import { test } from 'node:test';
import { fileURLToPath } from 'node:url';
import { createElement } from 'react';
import { renderToStaticMarkup } from 'react-dom/server';
import { createServer } from 'vite';

test('project and session menu actions have readable text in both themes', async () => {
  const server = await createServer({
    root: fileURLToPath(new URL('../../../', import.meta.url)),
    server: { middlewareMode: true, hmr: false, ws: false, watch: null },
    appType: 'custom',
    logLevel: 'silent',
  });
  try {
    const { SessionMenuAction } = await server.ssrLoadModule('/src/pages/Chat/ExternalSessionPicker.tsx');
    assert.equal(typeof SessionMenuAction, 'function', 'Both node menus should use the themed action button');
    const markup = renderToStaticMarkup(createElement(SessionMenuAction, { onClick() {} }, 'Copy directory'));
    const classes = markup.match(/ class="([^"]+)"/)?.[1].split(' ') ?? [];
    for (const style of ['text-gray-800', 'dark:text-gray-100', 'dark:hover:bg-gray-800', 'focus-visible:outline-accent']) {
      assert.ok(classes.includes(style), `Missing ${style} on the menu action`);
    }
  } finally {
    await server.close();
  }
});
