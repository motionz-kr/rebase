import { expect, type Page } from '@playwright/test';
import { MYSQL, REDIS } from './dbProbe';

// Create a MySQL connection profile via the UI form and open it. Assumes a fresh
// (profile-less) app instance. Leaves the connection panel visible.
export async function connectMySql(win: Page, name = 'E2E MySQL', database = MYSQL.database) {
  await win.getByRole('button', { name: '새 연결', exact: true }).click();
  const form = win.locator('.conn-form');
  await form.locator('label:text-is("Profile name") + input').fill(name);
  await form.locator('label:text-is("Host") + input').fill(MYSQL.host);
  await form.locator('label:text-is("Port") + input').fill(String(MYSQL.port));
  await form.locator('label:text-is("Database") + input').fill(database);
  await form.locator('label:text-is("Username") + input').fill(MYSQL.username);
  await form.locator('label:has-text("Password") + input').fill(MYSQL.password);
  await form.locator('button[type="submit"]').click();

  const row = win.locator('.conn-list .conn-row').filter({ hasText: name });
  await expect(row).toBeVisible();
  await row.click();
  await expect(win.locator('.conn-panel .editor-toolbar')).toBeVisible({ timeout: 20_000 });
}

// Create a Redis connection profile via the UI form and open it. Assumes a fresh
// (profile-less) app instance. Leaves the Redis pane (keyspace + inspector) visible.
export async function connectRedis(win: Page, name = 'E2E Redis') {
  await win.getByRole('button', { name: '새 연결', exact: true }).click();
  const form = win.locator('.conn-form');
  // Switch the driver to Redis (hides the Database text field, shows DB index).
  await form.locator('select').first().selectOption('redis');
  await form.locator('label:text-is("Profile name") + input').fill(name);
  await form.locator('label:text-is("Host") + input').fill(REDIS.host);
  await form.locator('label:text-is("Port") + input').fill(String(REDIS.port));
  await form.locator('button[type="submit"]').click();

  const row = win.locator('.conn-list .conn-row').filter({ hasText: name });
  await expect(row).toBeVisible();
  await row.click();
  // The keyspace explorer (with its scan box) renders inline in the sidebar.
  await expect(win.locator('.redis-search')).toBeVisible({ timeout: 20_000 });
}

// Replace the Monaco editor contents with `sql`, dismissing any autocomplete popup.
export async function typeQuery(win: Page, sql: string) {
  const editor = win.locator('.conn-panel .monaco-editor').first();
  await editor.click();
  await win.keyboard.press('ControlOrMeta+a');
  await win.keyboard.insertText(sql);
  await win.keyboard.press('Escape');
}
