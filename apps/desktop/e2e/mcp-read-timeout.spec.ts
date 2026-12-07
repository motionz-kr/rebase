import { spawn } from 'node:child_process';
import path from 'node:path';
import { createInterface } from 'node:readline';
import { performance } from 'node:perf_hooks';
import mysql, { type RowDataPacket } from 'mysql2/promise';
import { isPortOpen } from './dbProbe';
import { test, expect } from './fixtures';

test('MCP enforces the saved read limit and stops only the matching MySQL query', async ({ app, firstWindow: win }) => {
  test.setTimeout(90_000);
  const port = Number(process.env.E2E_MCP_MYSQL_PORT);
  const username = process.env.E2E_MCP_MYSQL_USER;
  const password = process.env.E2E_MCP_MYSQL_PASSWORD;
  const database = process.env.E2E_MCP_MYSQL_DATABASE;
  test.skip(!port || !username || password === undefined || !database || !await isPortOpen('127.0.0.1', port),
    'Requires the dedicated loopback MySQL fixture and its read-only account');

  const name = 'MCP read timeout fixture';
  const profile = await win.evaluate(async ({ name, port, username, password, database }) => {
    return window.electronAPI.createProfile({ name, driver: 'mysql', host: '127.0.0.1', port, username, database, readOnly: true }, password);
  }, { name, port, username: username!, password: password!, database: database! });
  expect(profile.success, profile.error).toBe(true);
  const connectionId = profile.data!.id!;
  const observer = await mysql.createConnection({ host: '127.0.0.1', port, user: username, password, database });

  let stopServer: (() => Promise<void>) | undefined;
  try {
    await win.reload();
    const row = win.locator('.conn-row').filter({ hasText: name });
    await row.locator('button[title="Edit profile"]').click();
    await win.getByRole('button', { name: 'MCP', exact: true }).click();
    await win.locator('.mcp-toggle input').check();
    const timeoutInput = win.getByRole('spinbutton', { name: '읽기 실행 상한 (초)' });
    await expect(timeoutInput).toHaveAttribute('placeholder', '30');
    await expect(timeoutInput).toBeEnabled();

    const enginePath = await win.evaluate(() => window.electronAPI.mcpEnginePath());
    const userData = await app.evaluate(({ app: electronApp }) => electronApp.getPath('userData'));
    const server = spawn(enginePath, ['-db', path.join(userData, 'metadata.db'), '-mcp', 'all'], { stdio: 'pipe' });
    server.stderr.resume();
    const lines = createInterface({ input: server.stdout });
    const replies = lines[Symbol.asyncIterator]();
    const exited = new Promise<void>((resolve) => server.once('close', () => resolve()));
    stopServer = async () => {
      server.stdin.end();
      const force = setTimeout(() => server.kill('SIGTERM'), 2_000);
      try { await exited; } finally { clearTimeout(force); lines.close(); }
    };

    const send = (message: Record<string, unknown>) => server.stdin.write(`${JSON.stringify({ jsonrpc: '2.0', ...message })}\n`);
    const read = async (id: number) => {
      const line = await replies.next();
      expect(line.done).toBe(false);
      const reply = JSON.parse(line.value) as { id: number; result: { isError?: boolean; content: [{ text: string }] } };
      expect(reply.id).toBe(id);
      return reply.result;
    };
    const select = (id: number, sql: string) => send({ id, method: 'tools/call', params: { name: 'run_select', arguments: { connectionId, sql } } });
    const running = async (marker: string) => {
      const [rows] = await observer.query<RowDataPacket[]>('SHOW PROCESSLIST');
      return rows.some((entry) => entry.Command === 'Query' && String(entry.Info).includes(marker));
    };

    send({ id: 1, method: 'initialize' });
    await read(1);
    send({ method: 'notifications/initialized' });
    select(2, 'WITH value AS (SELECT 19 AS result) SELECT result FROM value');
    const before = await read(2);
    expect(JSON.parse(before.content[0].text)).toMatchObject({ columns: ['result'], rows: [[19]], rowCount: 1 });

    const startedAt = performance.now();
    select(3, 'SELECT 1 AS task6460_default WHERE SLEEP(60) = 0');
    await expect.poll(() => running('task6460_default')).toBe(true);
    const timedOut = await read(3);
    const elapsedMs = performance.now() - startedAt;
    expect(elapsedMs).toBeGreaterThan(28_000);
    expect(elapsedMs).toBeLessThan(30_000);
    expect(timedOut).toMatchObject({ isError: true, content: [{ text: expect.stringContaining('상한 30초') }] });
    expect(timedOut.content[0].text).toContain('병원 또는 ID 범위');
    expect(await running('task6460_default')).toBe(false);

    await timeoutInput.fill('2');
    await win.getByRole('button', { name: '읽기 실행 상한 저장' }).click();
    await expect(win.getByRole('status').filter({ hasText: '읽기 실행 상한을 저장했습니다.' })).toBeVisible();
    select(4, 'SELECT 1 AS task6460_override WHERE SLEEP(60) = 0');
    await expect.poll(() => running('task6460_override'), { intervals: [50, 100] }).toBe(true);
    expect(await read(4)).toMatchObject({ isError: true, content: [{ text: expect.stringContaining('상한 2초') }] });
    expect(await running('task6460_override')).toBe(false);

    select(5, 'SELECT 1 AS task6460_cancelled WHERE SLEEP(60) = 0');
    await expect.poll(() => running('task6460_cancelled'), { intervals: [50, 100] }).toBe(true);
    send({ method: 'notifications/cancelled', params: { requestId: 5 } });
    select(6, 'WITH value AS (SELECT 19 AS result) SELECT result FROM value');
    expect(await read(6)).toEqual(before);
    expect(await running('task6460_cancelled')).toBe(false);
    await win.getByRole('button', { name: '새로 고침', exact: true }).first().click();
    await expect(win.locator('.mcp-activity-row[data-tool="run_select"] .mcp-activity-status.cancelled')).toHaveText('취소');
  } finally {
    await stopServer?.();
    await observer.end();
    await win.evaluate((id) => window.electronAPI.deleteProfile(id), connectionId).catch(() => undefined);
  }
});
