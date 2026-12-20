import { test as base, expect } from './fixtures';
import { isPortOpen, MYSQL } from './dbProbe';
import { typeQuery } from './helpers';
import { spawn, execFileSync, type ChildProcessWithoutNullStreams } from 'child_process';
import { createInterface } from 'readline';
import * as fs from 'fs';
import * as os from 'os';
import * as path from 'path';

const IDLE_LOSS_MESSAGE = 'DB 연결이 끊겼습니다. 이 문장의 결과는 확인되지 않았습니다. 다시 실행하면 새 연결로 실행합니다.';

// Returns the PID in a plugin PID file only if it is a plain integer > 1 and still names one of this fixture's
// fake processes (its command line contains the fixture directory). Anything else must never be signalled.
function ownedFixturePid(dir: string, value: string | number): number {
  try {
    const text = String(value).trim();
    if (!/^[0-9]+$/.test(text)) return 0;
    const pid = Number(text);
    if (!Number.isSafeInteger(pid) || pid <= 1) return 0;
    return execFileSync('ps', ['-o', 'command=', '-p', String(pid)], { encoding: 'utf8' }).includes(dir) ? pid : 0;
  } catch { return 0; }
}
function ownedPluginPid(dir: string, file: string): number {
  try { return ownedFixturePid(dir, fs.readFileSync(file, 'utf8')); } catch { return 0; }
}

type TunnelRecord = { sessionId: string; pid: number; port: number; profile: string; region: string; host: string; documentName: string; parameterNames: string[] };
type TerminationRecord = { sessionId: string; profile: string; region: string };
type FakeSSM = { dir: string; log: string; env: Record<string, string>; records(): TunnelRecord[]; terminations(): TerminationRecord[]; activeSessions(): string[] };
const test = base.extend<{ fakeSSM: FakeSSM; customDocumentPort: number }>({
  customDocumentPort: [MYSQL.port, { option: true }],
  fakeSSM: async ({ customDocumentPort }, use) => {
    test.skip(process.platform === 'win32', 'Fake AWS executable fixture uses POSIX shebangs');
    const dir = fs.mkdtempSync(path.join(os.tmpdir(), 'rebase-ssm-e2e-'));
    const log = path.join(dir, 'sessions.jsonl');
    fs.writeFileSync(path.join(dir, 'aws'), `#!${process.execPath}\n` + String.raw`
const net = require('net');
const fs = require('fs');
const args = process.argv.slice(2);
const option = (name) => args[args.indexOf(name) + 1];
const profile = args.includes('--profile') ? option('--profile') : '';
const listener = process.env.REBASE_E2E_ROLE === 'listener';
// Remote state survives tunnel SIGTERM/SIGKILL. Only an explicit API call clears it.
if (args[0] === 'ssm' && args[1] === 'terminate-session') {
  const sessionId = option('--session-id');
  if (!/^e2e-[0-9]+$/.test(sessionId)) process.exit(1);
  const stateFile = require('path').join(process.env.REBASE_E2E_SSM_DIR, 'active-' + sessionId);
  const record = JSON.parse(fs.readFileSync(stateFile, 'utf8'));
  if (record.profile !== profile || record.region !== option('--region')) process.exit(1);
  if (fs.existsSync(require('path').join(process.env.REBASE_E2E_SSM_DIR, 'delay-termination'))) {
    // Model API latency beyond the old three-second Desktop shutdown grace.
    Atomics.wait(new Int32Array(new SharedArrayBuffer(4)), 0, 0, 3500);
  }
  fs.appendFileSync(process.env.REBASE_E2E_SSM_LOG + '.terminated', JSON.stringify({ sessionId, profile, region: option('--region') }) + '\n');
  fs.unlinkSync(stateFile);
  process.exit(0);
}
if (profile === 'expired') { console.error('SSO token has expired secret-e2e-token'); process.exit(1); }
if (profile === 'denied') { console.error('AccessDeniedException User: arn:aws:sts::123:assumed-role/AWSReservedSSO_readonly secret-e2e-token'); process.exit(1); }
if (profile === 'missing-plugin') { console.error('SessionManagerPlugin is not found'); process.exit(1); }
const documentName = option('--document-name');
const params = JSON.parse(option('--parameters'));
const port = Number(params.localPortNumber[0]);
let remotePort, host;
if (documentName === 'AWS-StartPortForwardingSessionToRemoteHost') {
  if (params.host?.[0] !== 'db.e2e.invalid') process.exit(1);
  remotePort = Number(params.portNumber[0]); host = params.host[0];
} else if (documentName === 'Revisit-RdsPortForwarding') {
  if (JSON.stringify(Object.keys(params)) !== JSON.stringify(['localPortNumber'])) { console.error('InvalidParameters: document accepts localPortNumber only'); process.exit(1); }
  remotePort = Number(process.env.REBASE_E2E_CUSTOM_SSM_PORT); host = 'document.destination';
} else process.exit(1);
const sessionId = process.env.REBASE_E2E_SESSION_ID || 'e2e-' + process.pid;
const record = { sessionId, pid: process.pid, port, profile, region: option('--region'), host, documentName, parameterNames: Object.keys(params).sort() };
if (!listener) {
  fs.appendFileSync(process.env.REBASE_E2E_SSM_LOG, JSON.stringify(record) + '\n');
  fs.writeFileSync(require('path').join(process.env.REBASE_E2E_SSM_DIR, 'active-' + sessionId), JSON.stringify(record));
  console.log('\nStarting session with SessionId: ' + sessionId);
}
if (process.env.REBASE_E2E_SSM_PLUGIN === '1' && !listener) {
  // Like the real CLI, hand the tunnel to a separate plugin process: it owns the listener,
  // ignores SIGTERM and shares this process group. This CLI process only waits.
  const plugin = require('child_process').spawn(process.execPath, [__filename, ...args], { env: { ...process.env, REBASE_E2E_ROLE: 'listener', REBASE_E2E_SESSION_ID: sessionId }, stdio: ['ignore', 'inherit', 'inherit'] });
  fs.writeFileSync(require('path').join(process.env.REBASE_E2E_SSM_DIR, 'plugin-' + sessionId), String(plugin.pid));
  setInterval(() => {}, 1000);
  return;
}
if (profile === 'startup-failure') { console.error('failed to establish data channel secret-e2e-token'); process.exit(1); }
const sockets = new Set();
const server = net.createServer((client) => {
  if (profile === 'blocked') {
    fs.appendFileSync(process.env.REBASE_E2E_SSM_LOG + '.connections', sessionId + '\n');
    const payload = Buffer.from([0xff, 0x69, 0x04, ...Buffer.from("#HY000Host '192.0.2.10' is blocked")]);
    client.end(Buffer.concat([Buffer.from([payload.length, 0, 0, 0]), payload]));
    return;
  }
  const upstream = net.connect(remotePort, '127.0.0.1');
  sockets.add(client); sockets.add(upstream);
  client.pipe(upstream); upstream.pipe(client);
  const close = () => { client.destroy(); upstream.destroy(); sockets.delete(client); sockets.delete(upstream); };
  client.on('error', close); upstream.on('error', close); client.on('close', close); upstream.on('close', close);
});
const listen = () => server.listen(port, '127.0.0.1', () => {
  console.log('Port ' + port + ' opened for sessionId ' + sessionId + '.');
  console.log('Waiting for connections...');
});
if (profile === 'blocked') {
  console.log('Waiting for connections...');
  setTimeout(listen, 100);
} else {
  listen();
}
if (listener) process.on('SIGTERM', () => {});
else process.on('SIGTERM', () => { for (const socket of sockets) socket.destroy(); server.close(() => process.exit(0)); });
`);
    fs.chmodSync(path.join(dir, 'aws'), 0o755);
    fs.writeFileSync(path.join(dir, 'session-manager-plugin'), '#!/bin/sh\nexit 0\n', { mode: 0o755 });
    const fake: FakeSSM = {
      dir, log,
      env: { PATH: `${dir}${path.delimiter}${process.env.PATH ?? ''}`, REBASE_E2E_SSM_DIR: dir, REBASE_E2E_SSM_LOG: log, REBASE_E2E_CUSTOM_SSM_PORT: String(customDocumentPort) },
      records: () => fs.existsSync(log) ? fs.readFileSync(log, 'utf8').trim().split('\n').filter(Boolean).map((line) => JSON.parse(line)) : [],
      terminations: () => fs.existsSync(log + '.terminated') ? fs.readFileSync(log + '.terminated', 'utf8').trim().split('\n').filter(Boolean).map((line) => JSON.parse(line)) : [],
      activeSessions: () => fs.readdirSync(dir).filter((name) => name.startsWith('active-')).map((name) => name.slice('active-'.length)).sort(),
    };
    try { await use(fake); } finally {
      for (const record of fake.records()) { const pid = ownedFixturePid(dir, record.pid); if (pid) { try { process.kill(pid, 'SIGKILL'); } catch {} } }
      for (const name of fs.readdirSync(dir).filter((n) => n.startsWith('plugin-'))) { const pid = ownedPluginPid(dir, path.join(dir, name)); if (pid) { try { process.kill(pid, 'SIGKILL'); } catch {} } }
      fs.rmSync(dir, { recursive: true, force: true });
    }
  },
  launchEnv: async ({ fakeSSM }, use) => { await use(fakeSSM.env); },
});

async function fillSSM(win: import('@playwright/test').Page, profile = 'e2e') {
  await win.getByRole('button', { name: '새 연결' }).click();
  const form = win.locator('.conn-form');
  await form.locator('label:text-is("Profile name") + input').fill('SSM E2E');
  await win.getByLabel('접속 경로').selectOption('ssm');
  await win.getByLabel('AWS profile (선택)', { exact: true }).fill(profile);
  await win.getByLabel('AWS region', { exact: true }).fill('ap-northeast-2');
  await win.getByLabel('EC2 instance ID', { exact: true }).fill('i-0123456789abcdef0');
  await form.locator('label:text-is("Host") + input').fill('db.e2e.invalid');
  await form.locator('label:text-is("Database") + input').fill(MYSQL.database);
  return form;
}

async function stopMCP(child: ChildProcessWithoutNullStreams, signal?: NodeJS.Signals) {
  if (child.exitCode !== null || child.signalCode !== null) return;
  await new Promise<void>((resolve, reject) => {
    const timer = setTimeout(() => { child.kill('SIGKILL'); reject(new Error('MCP engine did not shut down gracefully')); }, 10000);
    child.once('exit', () => { clearTimeout(timer); resolve(); });
    if (signal) child.kill(signal); else child.stdin.end();
  });
}

async function sessionQuery(win: import('@playwright/test').Page, profileId: string, database: string, sessionId: string, sql: string) {
  return win.evaluate(({ profileId, database, sessionId, sql }) => new Promise<import('../../renderer/src/global').QueryStreamChunk[]>((resolve, reject) => {
    const queryId = `ssm-session-${crypto.randomUUID()}`;
    const chunks: import('../../renderer/src/global').QueryStreamChunk[] = [];
    const timer = setTimeout(() => { unsubscribe(); reject(new Error('SSM manual query timeout')); }, 15000);
    const unsubscribe = window.electronAPI.onQueryStreamChunk((id, chunk) => {
      if (id !== queryId) return;
      chunks.push(chunk);
      if (['done', 'error', 'policy'].includes(chunk.type)) { clearTimeout(timer); unsubscribe(); resolve(chunks); }
    });
    void window.electronAPI.executeQueryStream(queryId, profileId, sql, { database, sessionId }).then((result) => {
      if (!result.success) { clearTimeout(timer); unsubscribe(); reject(new Error(result.error)); }
    });
  }), { profileId, database, sessionId, sql });
}

function rpcClient(child: ChildProcessWithoutNullStreams) {
  const lines = createInterface({ input: child.stdout });
  const pending = new Map<number, { resolve(value: any): void; reject(error: Error): void }>();
  lines.on('line', (line) => {
    try { const value = JSON.parse(line); const call = pending.get(value.id); if (call) { pending.delete(value.id); call.resolve(value); } }
    catch { for (const call of pending.values()) call.reject(new Error(`Non-JSON data on MCP stdout: ${line}`)); }
  });
  lines.on('close', () => { for (const call of pending.values()) call.reject(new Error('MCP process closed')); });
  return (id: number, method: string, params: unknown) => new Promise<any>((resolve, reject) => {
    const timer = setTimeout(() => { pending.delete(id); reject(new Error('MCP timeout')); }, 15000);
    pending.set(id, { resolve: (value) => { clearTimeout(timer); resolve(value); }, reject: (error) => { clearTimeout(timer); reject(error); } });
    child.stdin.write(`${JSON.stringify({ jsonrpc: '2.0', id, method, params })}\n`);
  });
}

test('SSM settings and actionable connection errors in the real app', async ({ firstWindow: win }) => {
  const form = await fillSSM(win, 'expired');
  await form.getByRole('button', { name: 'Test', exact: true }).click();
  await expect(form.locator('.alert.error')).toContainText('aws sso login');
  await expect(form.locator('.alert.error')).not.toContainText('secret-e2e-token');
  await win.getByLabel('AWS profile (선택)', { exact: true }).fill('denied');
  await form.getByRole('button', { name: 'Test', exact: true }).click();
  await expect(form.locator('.alert.error')).toContainText('IAM');
  await win.getByLabel('AWS profile (선택)', { exact: true }).fill('missing-plugin');
  await form.getByRole('button', { name: 'Test', exact: true }).click();
  await expect(form.locator('.alert.error')).toContainText('session-manager-plugin');
  await form.locator('select').first().selectOption('redis');
  await expect(win.locator('.ssm-settings')).toHaveCount(0);
});

test('failed SSM startup terminates its remote session and backs off', async ({ firstWindow: win, fakeSSM }) => {
  const form = await fillSSM(win, 'startup-failure');
  const testButton = form.getByRole('button', { name: 'Test', exact: true });
  await testButton.click();
  await expect(form.locator('.alert.error')).toContainText('AWS SSM');
  await expect(form.locator('.alert.error')).not.toContainText('secret-e2e-token');
  await expect.poll(() => fakeSSM.terminations().length).toBe(1);
  await testButton.click();
  await expect(form.locator('.alert.error')).toContainText('후 다시 시도');
  expect(fakeSSM.records()).toHaveLength(1);
  expect(fakeSSM.activeSessions()).toEqual([]);
  await win.screenshot({ path: test.info().outputPath('ssm-failed-startup-cleanup.png') });
});

test('MySQL 1129 displays recovery guidance and prevents another SSM connection', async ({ firstWindow: win, fakeSSM }) => {
  const form = await fillSSM(win, 'blocked');
  const testButton = form.getByRole('button', { name: 'Test', exact: true });
  await testButton.click();
  await expect(form.locator('.alert.error')).toContainText('관리자에게 host_cache 초기화를 요청');
  await testButton.click();
  await expect(form.locator('.alert.error')).toContainText('관리자에게 host_cache 초기화를 요청');
  expect(fakeSSM.records()).toHaveLength(1);
  expect(fs.readFileSync(fakeSSM.log + '.connections', 'utf8').trim().split('\n')).toHaveLength(1);
  expect(fakeSSM.activeSessions()).toEqual([]);
});

test('unified MCP preserves the MySQL 1129 block across tool calls', async ({ app, firstWindow: win, fakeSSM }) => {
  const form = await fillSSM(win, 'blocked');
  await form.locator('label:text-is("Username") + input').fill('e2e');
  await form.locator('button[type="submit"]').click();
  const row = win.locator('.conn-row').filter({ hasText: 'SSM E2E' });
  await expect(row).toBeVisible();
  const { data: profiles } = await win.evaluate(() => window.electronAPI.listProfiles());
  const connectionId = profiles!.find((profile) => profile.name === 'SSM E2E')!.id!;
  await row.locator('button[title="Edit profile"]').click();
  await win.getByRole('button', { name: 'MCP', exact: true }).click();
  await win.locator('.mcp-toggle input').check();
  await expect.poll(async () => (await win.evaluate(() => window.electronAPI.listProfiles())).data!
    .find((profile) => profile.id === connectionId)?.mcpEnabled).toBe(true);

  const engine = await win.evaluate(() => window.electronAPI.mcpEnginePath());
  const userDir = await app.evaluate(({ app }) => app.getPath('userData'));
  const child = spawn(engine, ['-db', path.join(userDir, 'metadata.db'), '-mcp', 'all'], {
    env: { ...process.env, ...fakeSSM.env }, stdio: 'pipe',
  });
  child.stderr.on('data', () => undefined);
  try {
    const rpc = rpcClient(child);
    const init = await rpc(1, 'initialize', { protocolVersion: '2024-11-05', capabilities: {}, clientInfo: { name: 'ssm-e2e', version: '1' } });
    expect(init.error).toBeUndefined();
    const call = { name: 'run_select', arguments: { connectionId, sql: 'SELECT 1' } };
    for (const requestId of [2, 3]) {
      const response = await rpc(requestId, 'tools/call', call);
      expect(response.result.isError).toBe(true);
      expect(response.result.content[0].text).toContain('관리자에게 host_cache 초기화를 요청');
    }
    expect(fakeSSM.records()).toHaveLength(1);
    expect(fs.readFileSync(fakeSSM.log + '.connections', 'utf8').trim().split('\n')).toHaveLength(1);
  } finally {
    await stopMCP(child);
  }
  expect(fakeSSM.activeSessions()).toEqual([]);
});

test('SIGKILLed MCP engine leaves no tunnel process while another engine keeps its own', async ({ app, firstWindow: win, fakeSSM }) => {
  test.skip(process.platform === 'win32', 'Engine-death cleanup is guaranteed on unix only');
  const form = await fillSSM(win, 'blocked');
  await form.locator('label:text-is("Username") + input').fill('e2e');
  await form.locator('button[type="submit"]').click();
  const row = win.locator('.conn-row').filter({ hasText: 'SSM E2E' });
  await expect(row).toBeVisible();
  const { data: profiles } = await win.evaluate(() => window.electronAPI.listProfiles());
  const connectionId = profiles!.find((profile) => profile.name === 'SSM E2E')!.id!;
  await row.locator('button[title="Edit profile"]').click();
  await win.getByRole('button', { name: 'MCP', exact: true }).click();
  await win.locator('.mcp-toggle input').check();
  await expect.poll(async () => (await win.evaluate(() => window.electronAPI.listProfiles())).data!
    .find((profile) => profile.id === connectionId)?.mcpEnabled).toBe(true);

  const engine = await win.evaluate(() => window.electronAPI.mcpEnginePath());
  const userDir = await app.evaluate(({ app }) => app.getPath('userData'));
  const alive = (pid: number) => { try { process.kill(pid, 0); return true; } catch { return false; } };
  const groupOf = (pid: number) => execFileSync('ps', ['-o', 'pgid=', '-p', String(pid)], { encoding: 'utf8' }).trim();
  const pluginPid = (sessionId: string) => ownedPluginPid(fakeSSM.dir, path.join(fakeSSM.dir, `plugin-${sessionId}`));
  const engines: ChildProcessWithoutNullStreams[] = [];
  const rpcs: ReturnType<typeof rpcClient>[] = [];
  const outputs: Promise<string>[] = [];
  const startEngine = async (id: number) => {
    const child = spawn(engine, ['-db', path.join(userDir, 'metadata.db'), '-mcp', 'all'], { env: { ...process.env, ...fakeSSM.env, REBASE_E2E_SSM_PLUGIN: '1' }, stdio: 'pipe' });
    child.stderr.on('data', () => undefined);
    // Collect the whole stream until it closes, so late stray bytes cannot be missed.
    outputs.push(new Promise((resolve) => {
      let raw = '';
      child.stdout.on('data', (chunk) => { raw += String(chunk); });
      child.stdout.on('close', () => resolve(raw));
    }));
    engines.push(child);
    const rpc = rpcClient(child);
    rpcs.push(rpc);
    expect((await rpc(1, 'initialize', { protocolVersion: '2024-11-05', capabilities: {}, clientInfo: { name: `ssm-kill-e2e-${id}`, version: '1' } })).error).toBeUndefined();
    // The 1129 stand-in rejects the DB handshake, but the tunnel itself stays up and owned by this engine.
    const response = await rpc(2, 'tools/call', { name: 'run_select', arguments: { connectionId, sql: 'SELECT 1' } });
    expect(response.result.isError).toBe(true);
  };
  try {
    await startEngine(1);
    await startEngine(2);
    const [killed, survivor] = fakeSSM.records();
    expect(fakeSSM.records()).toHaveLength(2);
    expect(killed.port).not.toBe(survivor.port);
    const killedPlugin = pluginPid(killed.sessionId), survivorPlugin = pluginPid(survivor.sessionId);
    expect(killedPlugin).toBeGreaterThan(1);
    expect(survivorPlugin).toBeGreaterThan(1);
    // The supervisor leads the group, so its PID is the group id.
    const killedSupervisor = Number(groupOf(killed.pid)), survivorSupervisor = Number(groupOf(survivor.pid));
    expect(new Set([killed.pid, killedPlugin, killedSupervisor]).size).toBe(3);
    // CLI and its separate plugin share one process group (led by the engine's supervisor).
    expect(groupOf(killedPlugin)).toBe(groupOf(killed.pid));
    expect(groupOf(survivorPlugin)).toBe(groupOf(survivor.pid));
    expect(groupOf(killed.pid)).not.toBe(groupOf(survivor.pid));
    expect(await isPortOpen('127.0.0.1', killed.port)).toBe(true);
    expect(await isPortOpen('127.0.0.1', survivor.port)).toBe(true);

    engines[0].kill('SIGKILL');
    // Check liveness before touching the port: a connection probe can itself make an
    // orphaned stand-in exit (its output pipe is gone), which would hide a leak.
    await expect.poll(() => alive(killed.pid)).toBe(false);
    await expect.poll(() => alive(killedPlugin)).toBe(false);
    await expect.poll(() => alive(killedSupervisor)).toBe(false);
    expect(await isPortOpen('127.0.0.1', killed.port)).toBe(false);
    // The other engine's tunnel, its AWS CLI and its plugin are untouched.
    expect(await isPortOpen('127.0.0.1', survivor.port)).toBe(true);
    expect(alive(survivor.pid)).toBe(true);
    expect(alive(survivorPlugin)).toBe(true);
    expect(alive(survivorSupervisor)).toBe(true);
    // Only the local side is cleaned up; the remote session is left to AWS idle expiry.
    expect(fakeSSM.activeSessions()).toEqual([killed.sessionId, survivor.sessionId].sort());
    // The surviving engine still serves requests through its tunnel.
    const again = await rpcs[1](3, 'tools/call', { name: 'run_select', arguments: { connectionId, sql: 'SELECT 1' } });
    expect(again.result.isError).toBe(true);
    expect(fakeSSM.records()).toHaveLength(2);
    await stopMCP(engines[1]);
    await expect.poll(() => alive(survivor.pid)).toBe(false);
    await expect.poll(() => alive(survivorPlugin)).toBe(false);
    await expect.poll(() => alive(survivorSupervisor)).toBe(false);
  } finally {
    for (const child of engines) {
      if (child.exitCode === null && child.signalCode === null) await stopMCP(child).catch(() => undefined);
    }
  }
  // AWS CLI and plugin output must never leak into the MCP JSON-RPC stream (including the killed engine's).
  for (const raw of await Promise.all(outputs)) {
    const lines = raw.split('\n').filter(Boolean);
    expect(lines.length).toBeGreaterThan(0);
    for (const line of lines) {
      const message = JSON.parse(line);
      expect(message.jsonrpc, line).toBe('2.0');
      expect('id' in message || 'method' in message, line).toBe(true);
    }
  }
  expect(fakeSSM.activeSessions()).toEqual([fakeSSM.records()[0].sessionId]);
});

for (const db of [
  { driver: 'mysql', ...MYSQL },
  { driver: 'postgres', host: '127.0.0.1', port: Number(process.env.E2E_SSM_POSTGRES_PORT ?? 5432), database: 'postgres', username: 'postgres', password: process.env.E2E_SSM_POSTGRES_PASSWORD ?? 'postgres' },
]) {
 for (const mode of ['remote-host', 'document'] as const) {
 test.describe(`SSM ${db.driver} ${mode} local DB path`, () => {
  test.use({ customDocumentPort: db.port });
  test.beforeAll(async () => { test.skip(!await isPortOpen(db.host, db.port), `No local ${db.driver}; skip SSM DB flow`); });
  test('UI queries, saved settings, tunnel reuse/restart and independent MCP engine', async ({ app, firstWindow: win, fakeSSM }) => {
    test.setTimeout(90000);
    let id = ''; let secretRef = ''; let appClosed = false; let child: ChildProcessWithoutNullStreams | undefined;
    try {
      const form = await fillSSM(win, mode === 'document' ? 'default' : 'e2e');
      await form.locator('select').first().selectOption(db.driver);
      await form.locator('label:text-is("Database") + input').fill(db.database);
      await form.locator('label:text-is("Port") + input').fill(String(db.port));
      await form.locator('label:text-is("Username") + input').fill(db.username);
      await form.locator('label:has-text("Password") + input').fill(db.password);
      if (mode === 'document') {
        await win.getByLabel('SSM document', { exact: false }).fill('Revisit-RdsPortForwarding');
        await win.getByLabel('DB 목적지 설정', { exact: true }).selectOption('document');
        await expect(form.locator('label:text-is("Host") + input')).toHaveCount(0);
        await expect(form.locator('label:text-is("Port") + input')).toHaveCount(0);
      }
      await form.getByRole('button', { name: 'Test', exact: true }).click();
      await expect(win.locator('.ssm-test-success')).toBeVisible();
      await expect(win.locator('.ssm-test-success')).toContainText('연결 테스트에 성공');
      await win.screenshot({ path: test.info().outputPath('ssm-test-success.png') });
      await win.getByLabel('접속 경로').scrollIntoViewIfNeeded();
      await win.screenshot({ path: test.info().outputPath('ssm-config.png') });
      // Unsaved connection-test tunnels are released immediately.
      await expect.poll(async () => isPortOpen('127.0.0.1', fakeSSM.records()[0]?.port ?? 0)).toBe(false);
      expect(fakeSSM.activeSessions()).toEqual([]);
      expect(fakeSSM.terminations()).toHaveLength(1);
      await form.locator('button[type="submit"]').click();
      const row = win.locator('.conn-row').filter({ hasText: 'SSM E2E' });
      await expect(row).toContainText(mode === 'document' ? 'SSM · Revisit-RdsPortForwarding' : 'SSM · db.e2e.invalid');
      const saved = await win.evaluate(() => window.electronAPI.listProfiles());
      const profile = saved.data!.find((p) => p.name === 'SSM E2E')!; id = profile.id!; secretRef = profile.secretRef ?? '';
      expect(profile.ssm).toEqual({ profile: mode === 'document' ? 'default' : 'e2e', region: 'ap-northeast-2', instanceId: 'i-0123456789abcdef0', ...(mode === 'document' ? { documentName: 'Revisit-RdsPortForwarding', destinationMode: 'document' } : {}) });
      expect(profile.host).toBe(mode === 'document' ? '' : 'db.e2e.invalid');
      if (mode === 'document') expect(profile.port).toBe(0);
      expect(fakeSSM.records()[0].documentName).toBe(mode === 'document' ? 'Revisit-RdsPortForwarding' : 'AWS-StartPortForwardingSessionToRemoteHost');
      expect(fakeSSM.records()[0].parameterNames).toEqual(mode === 'document' ? ['localPortNumber'] : ['host', 'localPortNumber', 'portNumber']);
      await row.click();
      await expect(win.locator('.conn-panel .editor-toolbar')).toBeVisible({ timeout: 20000 });
      await typeQuery(win, 'SELECT 73 AS ssm_value');
      await win.locator('.conn-panel .editor-toolbar button', { hasText: 'Run' }).first().click();
      await expect(win.locator('.conn-panel .grid-body .grid-cell').first()).toContainText('73');
      const databases = await win.evaluate((profileId) => window.electronAPI.listDatabases(profileId), id);
      expect(databases.success).toBe(true);
      const tables = await win.evaluate(({ profileId, database }) => window.electronAPI.listTables(profileId, database), { profileId: id, database: db.database });
      expect(tables.success).toBe(true);
      expect(fakeSSM.records()).toHaveLength(2);
      const batch = await win.evaluate((profileId) => window.electronAPI.executeBatch(profileId, ['SELECT 71 AS ssm_batch']), id);
      expect(batch.success).toBe(true); expect(batch.data!.ok).toBe(true);
      const opened = await win.evaluate(({ profileId, database }) => window.electronAPI.querySession('open', profileId, database, '', true), { profileId: id, database: db.database });
      expect(opened.success).toBe(true);
      const sessionId = opened.data!.sessionId!;
      const manual = await sessionQuery(win, id, db.database, sessionId, 'SELECT 72 AS ssm_manual');
      expect(manual.some((chunk) => chunk.type === 'error')).toBe(false);
      expect(manual.find((chunk) => chunk.type === 'row')!.data).toEqual([72]);
      expect(fakeSSM.records()).toHaveLength(2);
      // Simulate a dropped SSM process: the next new DB operation starts a tunnel.
      process.kill(fakeSSM.records()[1].pid, 'SIGKILL');
      await expect.poll(async () => isPortOpen('127.0.0.1', fakeSSM.records()[1].port)).toBe(false);
      await expect.poll(() => fakeSSM.activeSessions()).toEqual([]);
      const broken = await sessionQuery(win, id, db.database, sessionId, 'SELECT 999 AS must_not_replay');
      expect(broken.some((chunk) => chunk.type === 'error')).toBe(true);
      expect(broken.some((chunk) => chunk.type === 'row')).toBe(false);
      expect(fakeSSM.records()).toHaveLength(2); // A broken manual transaction is never replayed on a new tunnel.
      await win.evaluate(({ profileId, database, sessionId }) => window.electronAPI.querySession('close', profileId, database, sessionId, true), { profileId: id, database: db.database, sessionId });
      // The UI tab's own query session is still bound to the killed tunnel. The first run reports the
      // lost connection (it is never replayed and never reconnects inside the run); running it again
      // is a new user action, which opens a new session and starts a new tunnel.
      const runButton = win.locator('.conn-panel .editor-toolbar button', { hasText: 'Run' }).first();
      await typeQuery(win, 'SELECT 75 AS ssm_value');
      await runButton.click();
      await expect(win.locator('.conn-panel .alert.error')).toContainText(IDLE_LOSS_MESSAGE);
      await expect(win.locator('.conn-panel .grid-body .grid-cell')).toHaveCount(0);
      expect(fakeSSM.records()).toHaveLength(2);
      await runButton.click();
      await expect(win.locator('.conn-panel .grid-body .grid-cell').first()).toContainText('75');
      expect(fakeSSM.records()).toHaveLength(3);
      await win.screenshot({ path: test.info().outputPath('ssm-query.png') });
      await row.locator('button[title="Edit profile"]').click();
      await expect(win.getByLabel('AWS region', { exact: true })).toHaveValue('ap-northeast-2');
      if (mode === 'document') {
        await expect(win.getByLabel('SSM document', { exact: false })).toHaveValue('Revisit-RdsPortForwarding');
        await expect(win.getByLabel('DB 목적지 설정', { exact: true })).toHaveValue('document');
      }
      // Test the edited route with its existing Keychain password.
      await win.locator('.conn-form').getByRole('button', { name: 'Test', exact: true }).click();
      await expect(win.locator('.ssm-test-success')).toBeVisible();
      await expect(win.locator('.ssm-test-success')).toContainText('연결 테스트에 성공');
      await win.getByRole('button', { name: 'MCP', exact: true }).click();
      await win.locator('.mcp-toggle input').check();
      await expect.poll(async () => (await win.evaluate(() => window.electronAPI.listProfiles())).data!.find((p) => p.id === id)!.mcpEnabled).toBe(true);
      await win.getByRole('button', { name: '기본 정보', exact: true }).click();
      await win.getByLabel('AWS region', { exact: true }).fill('us-east-1');
      await expect(win.locator('.ssm-test-success')).toHaveCount(0);
      await win.locator('.conn-form button[type="submit"]').click();
      const updated = (await win.evaluate(() => window.electronAPI.listProfiles())).data!.find((p) => p.id === id)!;
      expect(updated.mcpEnabled).toBe(true); expect(updated.ssm!.region).toBe('us-east-1');
      await expect.poll(async () => isPortOpen('127.0.0.1', fakeSSM.records()[2].port)).toBe(false);
      await expect.poll(() => fakeSSM.activeSessions()).toEqual([]);
      const engine = await win.evaluate(() => window.electronAPI.mcpEnginePath());
      const userDir = await app.evaluate(({ app }) => app.getPath('userData'));
      child = spawn(engine, ['-db', path.join(userDir, 'metadata.db'), '-mcp', id, '-token', 'mcp'], { env: { ...process.env, ...fakeSSM.env }, stdio: 'pipe' });
      child.stderr.on('data', () => undefined);
      const rpc = rpcClient(child);
      const init = await rpc(1, 'initialize', { protocolVersion: '2024-11-05', capabilities: {}, clientInfo: { name: 'ssm-e2e', version: '1' } });
      expect(init.error).toBeUndefined();
      const result = await rpc(2, 'tools/call', { name: 'run_select', arguments: { sql: 'SELECT 74 AS ssm_mcp_value' } });
      expect(result.result.isError).not.toBe(true); expect(result.result.content[0].text).toContain('74');
      expect(fakeSSM.records()).toHaveLength(4);
      expect(fakeSSM.records()[3].region).toBe('us-east-1');
      const again = await rpc(3, 'tools/call', { name: 'run_select', arguments: { sql: 'SELECT 76 AS ssm_mcp_value' } });
      expect(again.result.content[0].text).toContain('76'); expect(fakeSSM.records()).toHaveLength(4);
      for (let i = 0; i < 8; i++) {
        const repeated = await rpc(10 + i, 'tools/call', { name: 'run_select', arguments: { sql: 'SELECT 76 AS ssm_mcp_value' } });
        expect(repeated.result.isError).not.toBe(true);
      }
      expect(fakeSSM.records()).toHaveLength(4);
      expect(fakeSSM.activeSessions()).toEqual([fakeSSM.records()[3].sessionId]);
      // Both engines hold live tunnels at the same time and must use distinct ports.
      // Saving the profile above closed the desktop tunnel, so the UI tab's session is lost: the first
      // run reports it without starting a tunnel; the rerun opens a new session on a new tunnel.
      await typeQuery(win, 'SELECT 78 AS ssm_parallel_desktop');
      await runButton.click();
      await expect(win.locator('.conn-panel .alert.error')).toContainText(IDLE_LOSS_MESSAGE);
      await expect(win.locator('.conn-panel .grid-body .grid-cell')).toHaveCount(0);
      expect(fakeSSM.records()).toHaveLength(4);
      await runButton.click();
      await expect(win.locator('.conn-panel .grid-body .grid-cell').first()).toHaveText('78');
      expect(fakeSSM.records()).toHaveLength(5);
      expect(fakeSSM.records()[3].port).not.toBe(fakeSSM.records()[4].port);
      expect(await isPortOpen('127.0.0.1', fakeSSM.records()[3].port)).toBe(true);
      expect(await isPortOpen('127.0.0.1', fakeSSM.records()[4].port)).toBe(true);
      await stopMCP(child);
      await expect.poll(async () => isPortOpen('127.0.0.1', fakeSSM.records()[3].port)).toBe(false);
      expect(fakeSSM.activeSessions()).toEqual([fakeSSM.records()[4].sessionId]);
      expect(await isPortOpen('127.0.0.1', fakeSSM.records()[4].port)).toBe(true);
      await typeQuery(win, 'SELECT 77 AS ssm_after_mcp');
      await win.locator('.conn-panel .editor-toolbar button', { hasText: 'Run' }).first().click();
      await expect(win.locator('.conn-panel .grid-body .grid-cell').first()).toHaveText('77');
      expect(fakeSSM.records()).toHaveLength(5);
      // SIGTERM must stop a standalone MCP engine even with stdin still open.
      child = spawn(engine, ['-db', path.join(userDir, 'metadata.db'), '-mcp', id, '-token', 'mcp'], { env: { ...process.env, ...fakeSSM.env }, stdio: 'pipe' });
      child.stderr.on('data', () => undefined);
      const signalRPC = rpcClient(child);
      expect((await signalRPC(1, 'initialize', { protocolVersion: '2024-11-05', capabilities: {}, clientInfo: { name: 'ssm-signal-e2e', version: '1' } })).error).toBeUndefined();
      const signalResult = await signalRPC(2, 'tools/call', { name: 'run_select', arguments: { sql: 'SELECT 79 AS ssm_signal' } });
      expect(signalResult.result.isError).not.toBe(true); expect(signalResult.result.content[0].text).toContain('79');
      expect(fakeSSM.records()).toHaveLength(6);
      expect(fakeSSM.records()[5].port).not.toBe(fakeSSM.records()[4].port);
      await stopMCP(child, 'SIGTERM');
      expect(child.signalCode).not.toBe('SIGKILL');
      await expect.poll(async () => isPortOpen('127.0.0.1', fakeSSM.records()[5].port)).toBe(false);
      expect(fakeSSM.activeSessions()).toEqual([fakeSSM.records()[4].sessionId]);
      expect(await isPortOpen('127.0.0.1', fakeSSM.records()[4].port)).toBe(true);
      // Desktop shutdown also cleans its own live tunnel, independently of MCP.
      fs.writeFileSync(path.join(fakeSSM.dir, 'delay-termination'), '');
      await app.close(); appClosed = true;
      await expect.poll(async () => isPortOpen('127.0.0.1', fakeSSM.records()[4].port)).toBe(false);
      expect(fakeSSM.activeSessions()).toEqual([]);
      expect(fakeSSM.terminations().map((r) => r.sessionId).sort()).toEqual(fakeSSM.records().map((r) => r.sessionId).sort());
    } finally {
      if (child) await stopMCP(child);
      if (id && !appClosed) await win.evaluate((profileId) => window.electronAPI.deleteProfile(profileId), id);
      if (appClosed && secretRef && process.platform === 'darwin') {
        try { execFileSync('security', ['delete-generic-password', '-s', 'AntigravityDBDesktop', '-a', secretRef], { stdio: 'ignore' }); } catch {}
      }
    }
  });
});

}
}
