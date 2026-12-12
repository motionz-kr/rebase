import { test, expect } from './fixtures';
import path from 'node:path';

test('only the main Rebase window can use its privileged IPC', async ({ app, firstWindow }) => {
  const health = await firstWindow.evaluate(() => window.electronAPI.checkEngineHealth());
  expect(health.success).toBe(true);

  const preload = path.resolve(__dirname, '..', 'dist', 'preload', 'index.js');
  const rejection = await app.evaluate(async ({ BrowserWindow }, preload) => {
    const main = BrowserWindow.getAllWindows()[0];
    const auxiliary = new BrowserWindow({
      show: false,
      webPreferences: { preload, contextIsolation: true, sandbox: true },
    });
    try {
      await auxiliary.loadURL(main.webContents.getURL());
      return await auxiliary.webContents.executeJavaScript(
        'window.electronAPI.getTheme().then(() => "", error => error.message)',
      );
    } finally {
      auxiliary.destroy();
    }
  }, preload);
  expect(rejection).toContain('untrusted renderer');
});

test('keeps the app document open and hands new web links to the default browser', async ({ app, firstWindow }) => {
  await app.evaluate(({ shell }) => {
    const urls: string[] = [];
    Reflect.set(globalThis, 'rebaseTestExternalURLs', urls);
    shell.openExternal = async (url: string) => { urls.push(url); };
  });

  const entryURL = firstWindow.url();
  await firstWindow.evaluate(() => {
    const external = document.createElement('a');
    external.href = 'https://example.com/docs';
    external.target = '_blank';
    external.textContent = 'Example documentation';
    document.body.prepend(external);

    const sameWindow = document.createElement('a');
    sameWindow.href = 'about:blank';
    sameWindow.textContent = 'Blank page';
    document.body.prepend(sameWindow);
  });

  await firstWindow.getByRole('link', { name: 'Example documentation' }).click();
  await expect.poll(() => app.evaluate(() => Reflect.get(globalThis, 'rebaseTestExternalURLs'))).toEqual([
    'https://example.com/docs',
  ]);
  expect(app.windows()).toHaveLength(1);

  await firstWindow.getByRole('link', { name: 'Blank page' }).click();
  await expect(firstWindow).toHaveURL(entryURL);
  await expect(firstWindow.getByRole('button', { name: '새 연결' })).toBeVisible();
});
