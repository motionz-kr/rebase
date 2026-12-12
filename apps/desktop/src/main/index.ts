import { app, BrowserWindow, ipcMain, shell, dialog, nativeTheme } from 'electron';
import * as path from 'path';
import * as fs from 'fs';
import * as http from 'http';
import * as crypto from 'crypto';
import * as readline from 'readline';
import { pathToFileURL } from 'url';
import { execFile, spawn } from 'child_process';
import { EngineManager } from './engine_manager';
import { connectionErrorMessage } from './connectionErrorMessage';
import { UpdateService } from './updateService';
import { detectClients, applyClient } from './mcpClients';
import { externalLinkURL, isAppRendererURL } from './rendererSecurity';
import isDev from 'electron-is-dev';
import {
  type ThemeSource,
  type ResolvedTheme,
  DEFAULT_SOURCE,
  isThemeSource,
  backgroundForResolved,
  loadThemeSource,
  saveThemeSource,
} from './theme';

let mainWindow: BrowserWindow | null = null;
let engineManager: EngineManager | null = null;
let updateService: UpdateService | null = null;
let launchToken: string = '';

// In-flight query stream requests, keyed by queryId, so they can be aborted on
// explicit cancel or when the window closes (otherwise the socket leaks until
// the engine finishes the query).
const activeStreams = new Map<string, http.ClientRequest>();

function abortStream(queryId: string): void {
  const req = activeStreams.get(queryId);
  if (req) {
    req.destroy();
    activeStreams.delete(queryId);
  }
}

function abortAllStreams(): void {
  for (const req of activeStreams.values()) {
    req.destroy();
  }
  activeStreams.clear();
}

// Synchronously kill the engine if the main process is torn down abruptly
// (crash, SIGINT/SIGTERM). will-quit does not fire in those cases, so without
// this the Go engine can survive as an orphan holding DB connections.
let cleanedUp = false;
function killEngineSync(): void {
  if (cleanedUp) return;
  cleanedUp = true;
  abortAllStreams();
  engineManager?.killSync();
}
process.on('exit', killEngineSync);
process.on('SIGINT', () => {
  killEngineSync();
  process.exit(0);
});
process.on('SIGTERM', () => {
  killEngineSync();
  process.exit(0);
});

const handshakePath = path.join(app.getPath('temp'), `db-handshake-${crypto.randomUUID()}.json`);
// ENGINE_BINARY_PATH lets tests (and unusual deploys) point at an explicit
// engine binary; otherwise resolve relative to the dev tree or packaged resources.
const engineExecutable = process.platform === 'win32' ? 'app-engine.exe' : 'app-engine';
const binaryPath = process.env.ENGINE_BINARY_PATH
  ? process.env.ENGINE_BINARY_PATH
  : isDev
  ? path.join(__dirname, '..', '..', 'bin', engineExecutable)
  : path.join(process.resourcesPath, 'bin', engineExecutable);

const rendererURL = isDev
  ? 'http://localhost:5173/'
  : pathToFileURL(
      path.join(
        app.isPackaged ? process.resourcesPath : path.resolve(__dirname, '..', '..', '..'),
        'renderer', 'dist', 'index.html',
      ),
    ).href;

function handleAppIPC(channel: string, listener: Parameters<typeof ipcMain.handle>[1]): void {
  ipcMain.handle(channel, (event, ...args) => {
    const contents = mainWindow?.webContents;
    const frame = event.senderFrame;
    if (!contents || event.sender !== contents || !frame || frame !== contents.mainFrame ||
        !isAppRendererURL(frame.url, rendererURL)) {
      throw new Error('IPC request rejected: untrusted renderer');
    }
    return listener(event, ...args);
  });
}

async function checkGoEngineHealth(port: number, token: string): Promise<boolean> {
  return new Promise((resolve) => {
    const req = http.request(
      {
        host: '127.0.0.1',
        port,
        path: '/health',
        method: 'GET',
        headers: {
          'X-App-Engine-Token': token,
        },
        timeout: 1000,
      },
      (res) => {
        let body = '';
        res.on('data', (chunk) => {
          body += chunk;
        });
        res.on('end', () => {
          try {
            const data = JSON.parse(body);
            resolve(data.ready === true);
          } catch (e) {
            resolve(false);
          }
        });
      }
    );

    req.on('error', () => {
      resolve(false);
    });

    req.on('timeout', () => {
      req.destroy();
      resolve(false);
    });

    req.end();
  });
}

async function startEngineAndApp() {
  launchToken = crypto.randomBytes(32).toString('hex');
  engineManager = new EngineManager({
    binaryPath,
    handshakePath,
    token: launchToken,
    dbPath: process.env.ENGINE_DB_PATH || undefined,
  });

  console.log('Starting Go engine at:', binaryPath);
  const started = await engineManager.start();
  if (!started) {
    console.error('Go engine failed to start.');
  } else {
    console.log(`Go engine started on port ${engineManager.getPort()} (PID: ${engineManager.getPid()})`);
  }

  // Restore the persisted theme choice and keep the renderer in sync when the OS
  // appearance changes while in 'system' mode.
  nativeTheme.themeSource = loadThemeSource(themeFilePath());
  nativeTheme.on('updated', () => broadcastTheme());
  createWindow();
}

// Resolve the brand icon shipped in build/. Present in dev and unpackaged runs;
// packaged builds embed the icon via electron-builder (mac .icns, win .exe), so a
// missing file here is expected and simply skipped.
function resolveIconPath(): string | undefined {
  const p = path.join(app.getAppPath(), 'build', 'icon.png');
  return fs.existsSync(p) ? p : undefined;
}

function themeFilePath(): string {
  return path.join(app.getPath('userData'), 'theme.json');
}

function resolvedTheme(): ResolvedTheme {
  return nativeTheme.shouldUseDarkColors ? 'dark' : 'light';
}

function broadcastTheme(): void {
  const payload = { source: nativeTheme.themeSource as ThemeSource, resolved: resolvedTheme() };
  for (const w of BrowserWindow.getAllWindows()) {
    w.webContents.send('theme-updated', payload);
  }
}

function createWindow() {
  const iconPath = resolveIconPath();
  mainWindow = new BrowserWindow({
    width: 900,
    height: 700,
    minWidth: 640,
    minHeight: 420,
    resizable: true,
    title: 'Rebase',
    // Window icon for Windows/Linux (taskbar, title bar). macOS ignores this and
    // uses the app bundle icon; its dev dock icon is set via app.dock below.
    ...(process.platform !== 'darwin' && iconPath ? { icon: iconPath } : {}),
    // Hide the OS title bar but keep the native traffic-light buttons (macOS),
    // so the app's own header fills that space and matches the theme. The header
    // is the drag region (-webkit-app-region: drag in CSS).
    titleBarStyle: 'hiddenInset',
    backgroundColor: backgroundForResolved(resolvedTheme()),
    webPreferences: {
      preload: path.join(__dirname, '..', 'preload', 'index.js'),
      nodeIntegration: false,
      contextIsolation: true,
      sandbox: true,
      additionalArguments: [
        `--theme=${resolvedTheme()}`,
        `--theme-source=${nativeTheme.themeSource}`,
      ],
    },
  });

  // macOS dock icon for dev/unpackaged runs (packaged builds use the .icns bundle).
  if (process.platform === 'darwin' && iconPath) {
    app.dock?.setIcon(iconPath);
  }

  const window = mainWindow;
  const contents = window.webContents;
  contents.on('will-frame-navigate', (event) => event.preventDefault());
  contents.on('will-navigate', (event) => event.preventDefault());
  contents.on('will-redirect', (event) => event.preventDefault());
  contents.on('did-navigate', (_event, url) => {
    // Some renderer-initiated navigations complete without a cancellable event.
    if (!isAppRendererURL(url, rendererURL)) {
      void window.loadURL(rendererURL);
    }
  });
  contents.setWindowOpenHandler(({ url }) => {
    const externalURL = externalLinkURL(url);
    if (externalURL && isAppRendererURL(contents.mainFrame.url, rendererURL)) {
      void shell.openExternal(externalURL).catch(() => {
        console.error('Could not open an external link.');
      });
    }
    return { action: 'deny' };
  });

  if (isDev) {
    // In dev, clear the cache so edited CSS/JS is never served stale.
    contents.session.clearCache().finally(() => {
      if (!window.isDestroyed()) void window.loadURL(rendererURL);
    });
    contents.openDevTools();
  } else {
    void window.loadURL(rendererURL);
  }

  // Auto-update: one service for the app, re-attached to the current window.
  // It checks once after the page loads (a no-op in dev / unsigned-disabled).
  if (!updateService) updateService = new UpdateService();
  updateService.attach(mainWindow);
  mainWindow.webContents.once('did-finish-load', () => void updateService?.check());

  mainWindow.on('closed', () => {
    // Tear down any in-flight query streams; their 'line' handlers would
    // otherwise keep firing against a destroyed window and the sockets leak.
    abortAllStreams();
    mainWindow = null;
  });
}

app.whenReady().then(() => {
  // Auto-update IPC (registered once; the service is created in createWindow).
  handleAppIPC('update-check', () => updateService?.check());
  handleAppIPC('update-download', () => updateService?.download());
  handleAppIPC('update-install', () => updateService?.installAndRestart());
  handleAppIPC('update-open-page', () => updateService?.openReleasesPage());
  handleAppIPC('update-simulate', (_e, status) => updateService?.simulate(status));

  handleAppIPC('theme-get', () => ({
    source: nativeTheme.themeSource as ThemeSource,
    resolved: resolvedTheme(),
  }));
  handleAppIPC('theme-set-source', (_e, source: unknown) => {
    const next: ThemeSource = isThemeSource(source) ? source : DEFAULT_SOURCE;
    nativeTheme.themeSource = next;
    try {
      saveThemeSource(themeFilePath(), next);
    } catch (e) {
      console.error('Failed to persist theme choice:', e);
    }
    const payload = { source: next, resolved: resolvedTheme() };
    broadcastTheme();
    return payload;
  });

  handleAppIPC('check-engine-health', async () => {
    if (!engineManager || engineManager.getPort() === null) {
      return { success: false, error: 'Engine not started' };
    }
    const healthy = await checkGoEngineHealth(engineManager.getPort()!, launchToken);
    return {
      success: healthy,
      port: engineManager.getPort(),
      pid: engineManager.getPid(),
    };
  });

  async function requestEngine(options: {
    method: 'GET' | 'POST' | 'DELETE' | 'PUT';
    path: string;
    body?: any;
  }): Promise<any> {
    return new Promise((resolve, reject) => {
      if (!engineManager || engineManager.getPort() === null) {
        return reject(new Error('Engine not started'));
      }

      const port = engineManager.getPort()!;
      const headers: Record<string, string> = {
        'X-App-Engine-Token': launchToken,
      };

      let postData: string | undefined;
      if (options.body) {
        postData = JSON.stringify(options.body);
        headers['Content-Type'] = 'application/json';
        headers['Content-Length'] = Buffer.byteLength(postData).toString();
      }

      const req = http.request(
        {
          host: '127.0.0.1',
          port,
          path: options.path,
          method: options.method,
          headers,
        },
        (res) => {
          let body = '';
          res.on('data', (chunk) => {
            body += chunk;
          });
          res.on('end', () => {
            if (res.statusCode && res.statusCode >= 400) {
              // Failed Commit/Rollback controls keep a plain-text body and carry the
              // session state in a header so the renderer can discard lost sessions.
              const transactionState = res.headers['x-transaction-state'];
              reject(Object.assign(
                new Error(body || `Request failed with status ${res.statusCode}`),
                typeof transactionState === 'string' ? { transactionState } : {},
              ));
              return;
            }
            try {
              if (body) {
                resolve(JSON.parse(body));
              } else {
                resolve({ success: true });
              }
            } catch (e) {
              resolve(body);
            }
          });
        }
      );

      req.on('error', (err) => {
        reject(err);
      });

      if (postData) {
        req.write(postData);
      }
      req.end();
    });
  }

  handleAppIPC('list-profiles', async () => {
    try {
      const data = await requestEngine({ method: 'GET', path: '/profiles' });
      return { success: true, data };
    } catch (err: any) {
      return { success: false, error: err.message };
    }
  });

  handleAppIPC('discover-databases', async () => {
    try {
      const data = await requestEngine({ method: 'POST', path: '/database-discovery' });
      return { success: true, data };
    } catch (err: any) {
      return { success: false, error: err.message };
    }
  });

  handleAppIPC('create-profile', async (event, profile, password) => {
    try {
      const data = await requestEngine({
        method: 'POST',
        path: '/profiles',
        body: { profile, password },
      });
      return { success: true, data };
    } catch (err: any) {
      return { success: false, error: err.message };
    }
  });

  handleAppIPC('pick-ssh-file', async (_event, kind: unknown) => {
    if (kind !== 'identity' && kind !== 'known-hosts') return null;
    const result = await dialog.showOpenDialog({
      title: kind === 'identity' ? 'SSH 개인 키 선택' : 'SSH known_hosts 선택',
      properties: ['openFile', 'showHiddenFiles'],
    });
    return result.canceled ? null : result.filePaths[0] ?? null;
  });

  handleAppIPC('pick-sqlite-file', async () => {
    const result = await dialog.showOpenDialog({
      properties: ['openFile'],
      filters: [
        { name: 'SQLite Databases', extensions: ['db', 'sqlite', 'sqlite3', 'db3'] },
        { name: 'All Files', extensions: ['*'] },
      ],
    });
    if (result.canceled || result.filePaths.length === 0) return null;
    return result.filePaths[0];
  });

  handleAppIPC('update-profile', async (event, profile, password) => {
    try {
      const data = await requestEngine({ method: 'PUT', path: '/profiles', body: { profile, password } });
      return { success: true, data };
    } catch (err: any) {
      return { success: false, error: err.message };
    }
  });

  handleAppIPC('delete-profile', async (event, id) => {
    try {
      const data = await requestEngine({
        method: 'DELETE',
        path: `/profiles?id=${encodeURIComponent(id)}`,
      });
      return { success: true, data };
    } catch (err: any) {
      return { success: false, error: err.message };
    }
  });

  handleAppIPC('disconnect-profile', async (event, id) => {
    try {
      const data = await requestEngine({
        method: 'POST',
        path: `/profiles/disconnect?id=${encodeURIComponent(id)}`,
      });
      return { success: true, data };
    } catch (err: any) {
      return { success: false, error: err.message };
    }
  });

  handleAppIPC('test-connection', async (event, profile, password) => {
    try {
      const data = await requestEngine({
        method: 'POST',
        path: '/connection-test',
        body: { profile, password },
      });
      return { success: true, data };
    } catch (err: any) {
      return { success: false, error: connectionErrorMessage(err.message) };
    }
  });

  handleAppIPC('list-databases', async (event, profileId) => {
    try {
      const data = await requestEngine({
        method: 'GET',
        path: `/databases?profileId=${encodeURIComponent(profileId)}`,
      });
      return { success: true, data };
    } catch (err: any) {
      return { success: false, error: err.message };
    }
  });

  handleAppIPC('list-tables', async (event, profileId, database) => {
    try {
      const data = await requestEngine({
        method: 'GET',
        path: `/tables?profileId=${encodeURIComponent(profileId)}&database=${encodeURIComponent(database)}`,
      });
      return { success: true, data };
    } catch (err: any) {
      return { success: false, error: err.message };
    }
  });

  handleAppIPC('describe-table', async (event, profileId, database, table) => {
    try {
      const data = await requestEngine({
        method: 'GET',
        path: `/describe-table?profileId=${encodeURIComponent(profileId)}&database=${encodeURIComponent(database)}&table=${encodeURIComponent(table)}`,
      });
      return { success: true, data };
    } catch (err: any) {
      return { success: false, error: err.message };
    }
  });

  handleAppIPC('get-table-ddl', async (event, profileId, database, table) => {
    try {
      const data = await requestEngine({
        method: 'GET',
        path: `/table-ddl?profileId=${encodeURIComponent(profileId)}&database=${encodeURIComponent(database)}&table=${encodeURIComponent(table)}`,
      });
      return { success: true, data };
    } catch (err: any) {
      return { success: false, error: err.message };
    }
  });

  handleAppIPC('list-foreign-keys', async (event, profileId, database, table) => {
    try {
      const data = await requestEngine({ method: 'GET', path: `/foreign-keys?profileId=${encodeURIComponent(profileId)}&database=${encodeURIComponent(database)}&table=${encodeURIComponent(table)}` });
      return { success: true, data };
    } catch (err: any) {
      return { success: false, error: err.message };
    }
  });

  handleAppIPC('list-indexes', async (event, profileId, database, table) => {
    try {
      const data = await requestEngine({ method: 'GET', path: `/indexes?profileId=${encodeURIComponent(profileId)}&database=${encodeURIComponent(database)}&table=${encodeURIComponent(table)}` });
      return { success: true, data };
    } catch (err: any) {
      return { success: false, error: err.message };
    }
  });

  handleAppIPC('list-views', async (event, profileId, database) => {
    try {
      const data = await requestEngine({ method: 'GET', path: `/views?profileId=${encodeURIComponent(profileId)}&database=${encodeURIComponent(database)}` });
      return { success: true, data };
    } catch (err: any) {
      return { success: false, error: err.message };
    }
  });
  handleAppIPC('get-view-ddl', async (event, profileId, database, view) => {
    try {
      const data = await requestEngine({ method: 'GET', path: `/view-ddl?profileId=${encodeURIComponent(profileId)}&database=${encodeURIComponent(database)}&view=${encodeURIComponent(view)}` });
      return { success: true, data };
    } catch (err: any) {
      return { success: false, error: err.message };
    }
  });

  handleAppIPC('get-schema-completion', async (event, profileId, database) => {
    try {
      const data = await requestEngine({
        method: 'GET',
        path: `/schema-completion?profileId=${encodeURIComponent(profileId)}&database=${encodeURIComponent(database)}`,
      });
      return { success: true, data };
    } catch (err: any) {
      return { success: false, error: err.message };
    }
  });

  handleAppIPC('get-schema-graph', async (event, profileId, database) => {
    try {
      const data = await requestEngine({
        method: 'GET',
        path: `/schema-graph?profileId=${encodeURIComponent(profileId)}&database=${encodeURIComponent(database)}`,
      });
      return { success: true, data };
    } catch (err: any) {
      return { success: false, error: err.message };
    }
  });

  handleAppIPC('analyze-query', async (_event, profileId, query, database) => {
    try {
      const data = await requestEngine({
        method: 'POST',
        path: '/query/analyze',
        body: { profileId, query, database },
      });
      return { success: true, data };
    } catch (err: any) {
      return { success: false, error: err.message };
    }
  });

  handleAppIPC('execute-query-stream', async (event, queryId, profileId, query, options) => {
    try {
      if (!engineManager || engineManager.getPort() === null) {
        throw new Error('Engine not started');
      }

      const port = engineManager.getPort()!;
      const postData = JSON.stringify({
        profileId,
        database: options?.database ?? '',
        sessionId: options?.sessionId ?? '',
        query,
        queryId,
        allowWrite: options?.allowWrite ?? false,
        confirmDestructive: options?.confirmDestructive ?? false,
        maxRows: options?.maxRows ?? 0,
        fetchAll: options?.fetchAll ?? false,
        acknowledged: options?.acknowledged ?? false,
      });

      const req = http.request(
        {
          host: '127.0.0.1',
          port,
          path: '/query/execute',
          method: 'POST',
          headers: {
            'X-App-Engine-Token': launchToken,
            'Content-Type': 'application/json',
            'Content-Length': Buffer.byteLength(postData).toString(),
          },
        },
        (res) => {
          if (res.statusCode && res.statusCode >= 400) {
            let errBody = '';
            res.on('data', (c) => (errBody += c));
            res.on('end', () => {
              activeStreams.delete(queryId);
              if (!mainWindow) return;
              // The policy gate returns a structured JSON error (403 read-only,
              // 409 destructive-confirm) before any stream. Forward it as a
              // 'policy' chunk so the renderer can prompt instead of just failing.
              const status = res.statusCode!;
              if (status === 403 || status === 409) {
                try {
                  const parsed = JSON.parse(errBody);
                  if (parsed && parsed.code) {
                    mainWindow.webContents.send('query-stream-chunk', queryId, {
                      type: 'policy',
                      code: parsed.code,
                      message: parsed.error,
                      verb: parsed.verb,
                    });
                    return;
                  }
                } catch {
                  // fall through to generic error
                }
              }
              mainWindow.webContents.send('query-stream-chunk', queryId, {
                type: 'error',
                message: errBody || `Request failed with status ${res.statusCode}`,
              });
            });
            return;
          }

          const rl = readline.createInterface({
            input: res,
            terminal: false,
          });

          rl.on('line', (line) => {
            if (!line.trim()) return;
            try {
              const data = JSON.parse(line);
              if (mainWindow) {
                mainWindow.webContents.send('query-stream-chunk', queryId, data);
              }
            } catch (e) {
              console.error('Failed to parse NDJSON line:', e);
            }
          });

          // Stop tracking once the response is fully consumed or torn down.
          res.on('close', () => {
            rl.close();
            activeStreams.delete(queryId);
          });
        }
      );

      req.on('error', (err) => {
        activeStreams.delete(queryId);
        // 'aborted'/ECONNRESET from an intentional destroy() (cancel or window
        // close) is expected; don't surface it as a query error.
        if (mainWindow && !req.destroyed) {
          mainWindow.webContents.send('query-stream-chunk', queryId, {
            type: 'error',
            message: err.message,
          });
        }
      });

      activeStreams.set(queryId, req);
      req.write(postData);
      req.end();

      return { success: true };
    } catch (err: any) {
      return { success: false, error: err.message };
    }
  });

  handleAppIPC('query-session', async (_event, action, profileId, database, sessionId, readOnly, autoCommit) => {
    try {
      const data = await requestEngine({
        method: 'POST',
        path: '/query/session',
        body: { action, profileId, database, sessionId, readOnly, autoCommit },
      });
      return { success: true, data };
    } catch (err: any) {
      return { success: false, error: err.message, transactionState: err.transactionState };
    }
  });

  handleAppIPC('agent-run', async (event, runId, profileId, messages, options) => {
    try {
      if (!engineManager || engineManager.getPort() === null) {
        throw new Error('Engine not started');
      }
      const port = engineManager.getPort()!;
      const postData = JSON.stringify({
        profileId,
        messages,
        provider: options?.provider ?? 'stub',
        apiKey: options?.apiKey ?? '',
        model: options?.model ?? '',
        dataExposure: options?.dataExposure ?? 'unrestricted',
        responseLanguage: options?.responseLanguage ?? 'korean',
      });

      const req = http.request(
        {
          host: '127.0.0.1',
          port,
          path: '/agent/run',
          method: 'POST',
          headers: {
            'X-App-Engine-Token': launchToken,
            'Content-Type': 'application/json',
            'Content-Length': Buffer.byteLength(postData).toString(),
          },
        },
        (res) => {
          let sawDone = false;
          if (res.statusCode && res.statusCode >= 400) {
            let errBody = '';
            res.on('data', (c) => (errBody += c));
            res.on('end', () => {
              activeStreams.delete(runId);
              if (mainWindow) {
                mainWindow.webContents.send('agent-stream-chunk', runId, {
                  kind: 'error',
                  err: errBody || `Request failed with status ${res.statusCode}`,
                });
              }
            });
            return;
          }
          const rl = readline.createInterface({ input: res, terminal: false });
          rl.on('line', (line) => {
            if (!line.trim()) return;
            try {
              const data = JSON.parse(line);
              if (data?.kind === 'done') sawDone = true;
              if (mainWindow) mainWindow.webContents.send('agent-stream-chunk', runId, data);
            } catch (e) {
              console.error('Failed to parse agent NDJSON line:', e);
            }
          });
          res.on('close', () => {
            rl.close();
            activeStreams.delete(runId);
            if (!sawDone && mainWindow) {
              mainWindow.webContents.send('agent-stream-chunk', runId, { kind: 'done' });
            }
          });
        }
      );
      req.on('error', (err) => {
        activeStreams.delete(runId);
        if (mainWindow && !req.destroyed) {
          mainWindow.webContents.send('agent-stream-chunk', runId, { kind: 'error', err: err.message });
        }
      });

      activeStreams.set(runId, req);
      req.write(postData);
      req.end();
      return { success: true };
    } catch (err: any) {
      return { success: false, error: err.message };
    }
  });

  handleAppIPC('generate-narration', async (event, runId, profileId, system, messages, options) => {
    try {
      if (!engineManager || engineManager.getPort() === null) {
        throw new Error('Engine not started');
      }
      const port = engineManager.getPort()!;
      const postData = JSON.stringify({
        profileId,
        system,
        messages,
        provider: options?.provider,
        apiKey: options?.apiKey,
        model: options?.model,
      });

      const req = http.request(
        {
          host: '127.0.0.1',
          port,
          path: '/agent/complete',
          method: 'POST',
          headers: {
            'X-App-Engine-Token': launchToken,
            'Content-Type': 'application/json',
            'Content-Length': Buffer.byteLength(postData).toString(),
          },
        },
        (res) => {
          if (res.statusCode && res.statusCode >= 400) {
            let errBody = '';
            res.on('data', (c) => (errBody += c));
            res.on('end', () => {
              activeStreams.delete(runId);
              if (mainWindow) {
                mainWindow.webContents.send('agent-stream-chunk', runId, {
                  kind: 'error',
                  err: errBody || `Request failed with status ${res.statusCode}`,
                });
              }
            });
            return;
          }
          const rl = readline.createInterface({ input: res, terminal: false });
          rl.on('line', (line) => {
            if (!line.trim()) return;
            try {
              const data = JSON.parse(line);
              if (mainWindow) mainWindow.webContents.send('agent-stream-chunk', runId, data);
            } catch (e) {
              console.error('Failed to parse narration NDJSON line:', e);
            }
          });
          res.on('close', () => {
            rl.close();
            activeStreams.delete(runId);
          });
        }
      );
      req.on('error', (err) => {
        activeStreams.delete(runId);
        if (mainWindow && !req.destroyed) {
          mainWindow.webContents.send('agent-stream-chunk', runId, { kind: 'error', err: err.message });
        }
      });

      activeStreams.set(runId, req);
      req.write(postData);
      req.end();
      return { success: true };
    } catch (err: any) {
      return { success: false, error: err.message };
    }
  });

  // Agent API keys live in the OS keychain (via the engine), never in renderer
  // localStorage. These call the engine's /agent/key endpoint.
  function engineKeyRequest(
    method: 'GET' | 'POST' | 'DELETE',
    provider: string,
    body?: Record<string, unknown>
  ): Promise<any> {
    return new Promise((resolve) => {
      if (!engineManager || engineManager.getPort() === null) {
        resolve({ success: false, error: 'Engine not started' });
        return;
      }
      const port = engineManager.getPort()!;
      const payload = body ? JSON.stringify(body) : null;
      const path = method === 'POST' ? '/agent/key' : `/agent/key?provider=${encodeURIComponent(provider)}`;
      const headers: Record<string, string> = { 'X-App-Engine-Token': launchToken };
      if (payload) {
        headers['Content-Type'] = 'application/json';
        headers['Content-Length'] = Buffer.byteLength(payload).toString();
      }
      const req = http.request({ host: '127.0.0.1', port, path, method, headers }, (res) => {
        let data = '';
        res.on('data', (c) => (data += c));
        res.on('end', () => {
          if (res.statusCode && res.statusCode >= 400) {
            resolve({ success: false, error: data || `status ${res.statusCode}` });
            return;
          }
          try {
            resolve({ success: true, data: JSON.parse(data || '{}') });
          } catch {
            resolve({ success: true, data: {} });
          }
        });
      });
      req.on('error', (err) => resolve({ success: false, error: err.message }));
      if (payload) req.write(payload);
      req.end();
    });
  }

  handleAppIPC('agent-key-status', (_event, provider: string) => engineKeyRequest('GET', provider));
  handleAppIPC('agent-key-set', (_event, provider: string, key: string) =>
    engineKeyRequest('POST', provider, { provider, key })
  );
  handleAppIPC('agent-key-clear', (_event, provider: string) => engineKeyRequest('DELETE', provider));

  // Subscription OAuth login (e.g. Claude Pro/Max). Tokens live in the keychain
  // via the engine; the renderer only triggers the flow and pastes the code.
  function engineOAuthRequest(
    action: 'start' | 'complete' | 'status' | 'logout',
    provider: string,
    body?: Record<string, unknown>
  ): Promise<any> {
    return new Promise((resolve) => {
      if (!engineManager || engineManager.getPort() === null) {
        resolve({ success: false, error: 'Engine not started' });
        return;
      }
      const port = engineManager.getPort()!;
      let method: 'GET' | 'POST' | 'DELETE' = 'POST';
      let path = `/agent/oauth/${action}`;
      let payload: string | null = null;
      if (action === 'start' || action === 'complete') {
        payload = JSON.stringify(body ?? { provider });
      } else {
        method = action === 'logout' ? 'DELETE' : 'GET';
        path = `/agent/oauth/status?provider=${encodeURIComponent(provider)}`;
      }
      const headers: Record<string, string> = { 'X-App-Engine-Token': launchToken };
      if (payload) {
        headers['Content-Type'] = 'application/json';
        headers['Content-Length'] = Buffer.byteLength(payload).toString();
      }
      const req = http.request({ host: '127.0.0.1', port, path, method, headers }, (res) => {
        let data = '';
        res.on('data', (c) => (data += c));
        res.on('end', () => {
          if (res.statusCode && res.statusCode >= 400) {
            resolve({ success: false, error: data || `status ${res.statusCode}` });
            return;
          }
          try {
            resolve({ success: true, data: JSON.parse(data || '{}') });
          } catch {
            resolve({ success: true, data: {} });
          }
        });
      });
      req.on('error', (err) => resolve({ success: false, error: err.message }));
      if (payload) req.write(payload);
      req.end();
    });
  }

  handleAppIPC('agent-oauth-start', async (_event, provider: string) => {
    const res = await engineOAuthRequest('start', provider);
    if (res.success && res.data?.authorizeUrl) {
      void shell.openExternal(res.data.authorizeUrl as string);
    }
    return res;
  });
  handleAppIPC('agent-oauth-complete', (_event, provider: string, code: string) =>
    engineOAuthRequest('complete', provider, { provider, code })
  );
  handleAppIPC('agent-oauth-status', (_event, provider: string) => engineOAuthRequest('status', provider));
  handleAppIPC('agent-oauth-logout', (_event, provider: string) => engineOAuthRequest('logout', provider));

  // --- MCP server (expose connections to external AI clients) ---
  handleAppIPC('mcp-engine-path', () => binaryPath);
  handleAppIPC('mcp-detect-clients', () => detectClients());
  handleAppIPC('mcp-autoconnect', (_event, clientId: string) => {
    const res = applyClient(clientId, 'rebase-databases', { command: binaryPath, args: ['-mcp', 'all'] });
    return res.ok ? { success: true, data: { path: res.path, backup: res.backup } } : { success: false, error: res.error };
  });
  handleAppIPC('mcp-set-settings', (_event, profileId: string, enabled: boolean, dataExposure: string, scope?: unknown, writeMode?: string, readTimeoutSeconds?: number) => {
    return new Promise((resolve) => {
      if (!engineManager || engineManager.getPort() === null) {
        resolve({ success: false, error: 'Engine not started' });
        return;
      }
      const payload = JSON.stringify({ profileId, enabled, dataExposure, writeMode, readTimeoutSeconds, ...(scope ? { scope } : {}) });
      const req = http.request(
        {
          host: '127.0.0.1',
          port: engineManager.getPort()!,
          path: '/mcp/connection',
          method: 'POST',
          headers: {
            'X-App-Engine-Token': launchToken,
            'Content-Type': 'application/json',
            'Content-Length': Buffer.byteLength(payload).toString(),
          },
        },
        (res) => {
          let d = '';
          res.on('data', (c) => (d += c));
          res.on('end', () =>
            resolve(res.statusCode && res.statusCode < 400 ? { success: true } : { success: false, error: d || `status ${res.statusCode}` })
          );
        }
      );
      req.on('error', (e) => resolve({ success: false, error: e.message }));
      req.write(payload);
      req.end();
    });
  });

  // --- MCP remote servers (managed by the engine, called by AI clients) ---
  handleAppIPC('mcp-servers-list', async (_e, workspaceId: string) => {
    try {
      const data = await requestEngine({
        method: 'GET',
        path: `/mcp/servers?workspaceId=${encodeURIComponent(workspaceId)}`,
      });
      return { success: true, data };
    } catch (err: any) {
      return { success: false, error: err.message };
    }
  });

  handleAppIPC('mcp-servers-save', async (_e, server: unknown) => {
    try {
      const data = await requestEngine({
        method: 'POST',
        path: '/mcp/servers',
        body: server,
      });
      return { success: true, data };
    } catch (err: any) {
      return { success: false, error: err.message };
    }
  });

  handleAppIPC('mcp-servers-delete', async (_e, id: string) => {
    try {
      const data = await requestEngine({
        method: 'DELETE',
        path: `/mcp/servers?id=${encodeURIComponent(id)}`,
      });
      return { success: true, data };
    } catch (err: any) {
      return { success: false, error: err.message };
    }
  });

  handleAppIPC('mcp-servers-test', async (_e, payload: unknown) => {
    try {
      const data = await requestEngine({
        method: 'POST',
        path: '/mcp/servers/test',
        body: payload,
      });
      return { success: true, data };
    } catch (err: any) {
      return { success: false, error: err.message };
    }
  });

  handleAppIPC('mcp-servers-call', async (_e, payload: unknown) => {
    try {
      const data = await requestEngine({
        method: 'POST',
        path: '/mcp/servers/call',
        body: payload,
      });
      return { success: true, data };
    } catch (err: any) {
      return { success: false, error: err.message };
    }
  });

  handleAppIPC('mcp-activity-list', async (_e, filter?: { workspaceId?: string; profileId?: string; serverId?: string; limit?: number }) => {
    try {
      const params = new URLSearchParams();
      params.set('workspaceId', filter?.workspaceId || 'default');
      if (filter?.profileId) params.set('profileId', filter.profileId);
      if (filter?.serverId) params.set('serverId', filter.serverId);
      if (filter?.limit) params.set('limit', String(filter.limit));
      const data = await requestEngine({ method: 'GET', path: `/mcp/activity?${params.toString()}` });
      return { success: true, data };
    } catch (err: any) {
      return { success: false, error: err.message };
    }
  });

  handleAppIPC('mcp-activity-get', async (_e, id: string, workspaceId?: string) => {
    try {
      const params = new URLSearchParams({ workspaceId: workspaceId || 'default', id });
      const data = await requestEngine({ method: 'GET', path: `/mcp/activity?${params.toString()}` });
      return { success: true, data };
    } catch (err: any) {
      return { success: false, error: err.message };
    }
  });

  handleAppIPC('mcp-write-proposals-list', async (_e, profileId?: string, status?: string) => {
    try {
      const params = new URLSearchParams({ workspaceId: 'default' });
      if (profileId) params.set('profileId', profileId);
      if (status) params.set('status', status);
      const data = await requestEngine({ method: 'GET', path: `/mcp/write-proposals?${params.toString()}` });
      return { success: true, data };
    } catch (err: any) {
      return { success: false, error: err.message };
    }
  });

  handleAppIPC('mcp-write-proposal-action', async (_e, id: string, action: 'approve' | 'reject') => {
    try {
      const data = await requestEngine({ method: 'POST', path: '/mcp/write-proposals', body: { id, action } });
      return { success: true, data };
    } catch (err: any) {
      return { success: false, error: err.message };
    }
  });

  handleAppIPC('mcp-connection-proposals-list', async (_e, status?: string) => {
    try {
      const params = new URLSearchParams({ status: status || 'pending_approval' });
      const data = await requestEngine({ method: 'GET', path: `/mcp/connection-proposals?${params.toString()}` });
      return { success: true, data };
    } catch (err: any) {
      return { success: false, error: err.message };
    }
  });

  handleAppIPC('mcp-connection-proposal-action', async (_e, id: string, action: 'applied' | 'reject') => {
    try {
      const data = await requestEngine({ method: 'POST', path: '/mcp/connection-proposals', body: { id, action } });
      return { success: true, data };
    } catch (err: any) {
      return { success: false, error: err.message };
    }
  });

  // Strip the agent-harness / proxy overrides so a spawned claude uses the
  // user's own login (mirrors the engine's sanitizeEnv).
  function sanitizedEnv(): NodeJS.ProcessEnv {
    const env: NodeJS.ProcessEnv = {};
    for (const [k, v] of Object.entries(process.env)) {
      if (k === 'ANTHROPIC_BASE_URL' || k === 'ANTHROPIC_API_KEY' || k.startsWith('CLAUDE_CODE_')) continue;
      env[k] = v;
    }
    return env;
  }

  handleAppIPC('agent-cli-status', async (_event, tool: string) => {
    const cli = tool === 'codex' ? 'codex' : 'claude';
    const args = cli === 'codex' ? ['login', 'status'] : ['auth', 'status'];
    return new Promise((resolve) => {
      execFile(cli, args, { env: sanitizedEnv(), timeout: 10000 }, (err, stdout, stderr) => {
        const out = (stdout || '').trim();
        if (err && !out) {
          const notFound = /ENOENT/.test(String(err));
          resolve({
            success: true,
            data: { installed: !notFound, loggedIn: false, detail: notFound ? `${cli} CLI not found on PATH` : (stderr || String(err)).trim() },
          });
          return;
        }
        // claude emits JSON; codex emits a plain "Logged in using …" line.
        try {
          const j = JSON.parse(out);
          resolve({
            success: true,
            data: { installed: true, loggedIn: !!j.loggedIn, email: j.email, subscription: j.subscriptionType, authMethod: j.authMethod },
          });
        } catch {
          resolve({ success: true, data: { installed: true, loggedIn: /logged ?in/i.test(out), detail: out } });
        }
      });
    });
  });

  handleAppIPC('agent-cli-login', async (_event, tool: string) => {
    const cli = tool === 'codex' ? 'codex' : 'claude';
    const cmd = cli === 'codex' ? 'codex login' : 'claude auth login';
    try {
      if (process.platform === 'darwin') {
        spawn('osascript', ['-e', `tell application "Terminal" to do script "${cmd}"`, '-e', 'tell application "Terminal" to activate'], {
          detached: true,
          stdio: 'ignore',
        }).unref();
      } else {
        spawn(cli, cli === 'codex' ? ['login'] : ['auth', 'login'], { detached: true, stdio: 'ignore', env: sanitizedEnv() }).unref();
      }
      return { success: true };
    } catch (err: any) {
      return { success: false, error: err.message };
    }
  });

  handleAppIPC('agent-cancel', async (_event, runId) => {
    const req = activeStreams.get(runId);
    if (req) {
      req.destroy();
      activeStreams.delete(runId);
    }
    return { success: true };
  });

  handleAppIPC('execute-batch', async (event, profileId, statements) => {
    try {
      const data = await requestEngine({
        method: 'POST',
        path: '/query/execute-batch',
        body: { profileId, statements, allowWrite: true, confirmDestructive: true },
      });
      return { success: true, data };
    } catch (err: any) {
      return { success: false, error: err.message };
    }
  });

  handleAppIPC('cancel-query', async (event, queryId) => {
    // Tear down the local stream immediately. The engine derives the query
    // context from that request, so this is the reliable cancellation path even
    // when the separate cancellation endpoint is delayed by a long-running DB
    // operation. Keep the explicit server-side cancellation request in flight
    // as a best-effort accelerator for connectors that support it.
    void requestEngine({
      method: 'POST',
      path: '/query/cancel',
      body: { queryId },
    }).catch(() => undefined);
    abortStream(queryId);
    return { success: true };
  });

  handleAppIPC('redis-scan', async (event, profileId, pattern, cursor, count) => {
    try {
      const data = await requestEngine({
        method: 'GET',
        path: `/redis/scan?profileId=${encodeURIComponent(profileId)}&pattern=${encodeURIComponent(pattern)}&cursor=${cursor}&count=${count}`,
      });
      return { success: true, data };
    } catch (err: any) {
      return { success: false, error: err.message };
    }
  });

  handleAppIPC('redis-value', async (event, profileId, key) => {
    try {
      const data = await requestEngine({
        method: 'GET',
        path: `/redis/value?profileId=${encodeURIComponent(profileId)}&key=${encodeURIComponent(key)}`,
      });
      return { success: true, data };
    } catch (err: any) {
      return { success: false, error: err.message };
    }
  });

  handleAppIPC('redis-set', async (event, profileId, key, value) => {
    try {
      const data = await requestEngine({
        method: 'POST',
        path: '/redis/set',
        body: { profileId, key, value },
      });
      return { success: true, data };
    } catch (err: any) {
      return { success: false, error: err.message };
    }
  });

  handleAppIPC('redis-delete', async (event, profileId, key) => {
    try {
      const data = await requestEngine({
        method: 'POST',
        path: '/redis/del',
        body: { profileId, key },
      });
      return { success: true, data };
    } catch (err: any) {
      return { success: false, error: err.message };
    }
  });

  handleAppIPC('redis-expire', async (event, profileId, key, seconds) => {
    try {
      const data = await requestEngine({
        method: 'POST',
        path: '/redis/expire',
        body: { profileId, key, seconds },
      });
      return { success: true, data };
    } catch (err: any) {
      return { success: false, error: err.message };
    }
  });

  handleAppIPC('redis-rename', async (event, profileId, key, newKey) => {
    try {
      const data = await requestEngine({
        method: 'POST',
        path: '/redis/rename',
        body: { profileId, key, newKey },
      });
      return { success: true, data };
    } catch (err: any) {
      return { success: false, error: err.message };
    }
  });

  handleAppIPC('redis-command', async (event, profileId, args) => {
    try {
      const data = await requestEngine({
        method: 'POST',
        path: '/redis/command',
        body: { profileId, args },
      });
      return { success: true, data };
    } catch (err: any) {
      return { success: false, error: err.message };
    }
  });

  handleAppIPC('mongo-databases', async (event, profileId) => {
    try {
      const data = await requestEngine({
        method: 'POST',
        path: '/mongo/databases',
        body: { profileId },
      });
      return { success: true, data };
    } catch (err: any) {
      return { success: false, error: err.message };
    }
  });

  handleAppIPC('mongo-collections', async (event, profileId, database) => {
    try {
      const data = await requestEngine({
        method: 'POST',
        path: '/mongo/collections',
        body: { profileId, database },
      });
      return { success: true, data };
    } catch (err: any) {
      return { success: false, error: err.message };
    }
  });

  handleAppIPC('mongo-find', async (event, profileId, database, collection, opts) => {
    try {
      const data = await requestEngine({
        method: 'POST',
        path: '/mongo/find',
        body: {
          profileId,
          database,
          collection,
          filter: opts?.filter,
          projection: opts?.projection,
          sort: opts?.sort,
          skip: opts?.skip,
          limit: opts?.limit,
        },
      });
      return { success: true, data };
    } catch (err: any) {
      return { success: false, error: err.message };
    }
  });

  handleAppIPC('mongo-aggregate', async (event, profileId, database, collection, pipeline, limit) => {
    try {
      const data = await requestEngine({
        method: 'POST',
        path: '/mongo/aggregate',
        body: { profileId, database, collection, pipeline, limit },
      });
      return { success: true, data };
    } catch (err: any) {
      return { success: false, error: err.message };
    }
  });

  handleAppIPC('mongo-count', async (event, profileId, database, collection, filter) => {
    try {
      const data = await requestEngine({
        method: 'POST',
        path: '/mongo/count',
        body: { profileId, database, collection, filter },
      });
      return { success: true, data };
    } catch (err: any) {
      return { success: false, error: err.message };
    }
  });

  handleAppIPC('mongo-insert', async (event, profileId, database, collection, document) => {
    try {
      const data = await requestEngine({
        method: 'POST',
        path: '/mongo/insert',
        body: { profileId, database, collection, document },
      });
      return { success: true, data };
    } catch (err: any) {
      return { success: false, error: err.message };
    }
  });

  handleAppIPC('mongo-replace', async (event, profileId, database, collection, id, document) => {
    try {
      const data = await requestEngine({
        method: 'POST',
        path: '/mongo/replace',
        body: { profileId, database, collection, id, document },
      });
      return { success: true, data };
    } catch (err: any) {
      return { success: false, error: err.message };
    }
  });

  handleAppIPC('mongo-delete', async (event, profileId, database, collection, id) => {
    try {
      const data = await requestEngine({
        method: 'POST',
        path: '/mongo/delete',
        body: { profileId, database, collection, id },
      });
      return { success: true, data };
    } catch (err: any) {
      return { success: false, error: err.message };
    }
  });

  handleAppIPC('mongo-indexes', async (event, profileId, database, collection) => {
    try {
      const data = await requestEngine({
        method: 'POST',
        path: '/mongo/indexes',
        body: { profileId, database, collection },
      });
      return { success: true, data };
    } catch (err: any) {
      return { success: false, error: err.message };
    }
  });

  handleAppIPC('mongo-create-index', async (event, profileId, database, collection, keys, unique, name) => {
    try {
      const data = await requestEngine({
        method: 'POST',
        path: '/mongo/index/create',
        body: { profileId, database, collection, keys, unique, name },
      });
      return { success: true, data };
    } catch (err: any) {
      return { success: false, error: err.message };
    }
  });

  handleAppIPC('mongo-drop-index', async (event, profileId, database, collection, name) => {
    try {
      const data = await requestEngine({
        method: 'POST',
        path: '/mongo/index/drop',
        body: { profileId, database, collection, name },
      });
      return { success: true, data };
    } catch (err: any) {
      return { success: false, error: err.message };
    }
  });

  handleAppIPC('mongo-schema', async (event, profileId, database, collection, sampleSize) => {
    try {
      const data = await requestEngine({
        method: 'POST',
        path: '/mongo/schema',
        body: { profileId, database, collection, sampleSize },
      });
      return { success: true, data };
    } catch (err: any) {
      return { success: false, error: err.message };
    }
  });

  handleAppIPC('list-saved-queries', async (event, workspaceId) => {
    try {
      const data = await requestEngine({
        method: 'GET',
        path: `/saved-queries?workspaceId=${encodeURIComponent(workspaceId)}`,
      });
      return { success: true, data };
    } catch (err: any) {
      return { success: false, error: err.message };
    }
  });

  handleAppIPC('save-query', async (event, savedQuery) => {
    try {
      const data = await requestEngine({
        method: 'POST',
        path: '/saved-queries',
        body: savedQuery,
      });
      return { success: true, data };
    } catch (err: any) {
      return { success: false, error: err.message };
    }
  });

  handleAppIPC('delete-saved-query', async (event, id) => {
    try {
      const data = await requestEngine({
        method: 'DELETE',
        path: `/saved-queries?id=${encodeURIComponent(id)}`,
      });
      return { success: true, data };
    } catch (err: any) {
      return { success: false, error: err.message };
    }
  });

  handleAppIPC('list-templates', async (_e, workspaceId) => {
    try {
      const data = await requestEngine({ method: 'GET', path: `/templates?workspaceId=${encodeURIComponent(workspaceId)}` });
      return { success: true, data };
    } catch (err: any) { return { success: false, error: err.message }; }
  });
  handleAppIPC('save-template', async (_e, template) => {
    try {
      const data = await requestEngine({ method: 'POST', path: '/templates', body: template });
      return { success: true, data };
    } catch (err: any) { return { success: false, error: err.message }; }
  });
  handleAppIPC('delete-template', async (_e, id) => {
    try {
      const data = await requestEngine({ method: 'DELETE', path: `/templates?id=${encodeURIComponent(id)}` });
      return { success: true, data };
    } catch (err: any) { return { success: false, error: err.message }; }
  });

  handleAppIPC('list-query-history', async (event, workspaceId, profileId) => {
    try {
      const data = await requestEngine({
        method: 'GET',
        path: `/query-history?workspaceId=${encodeURIComponent(workspaceId)}&profileId=${encodeURIComponent(profileId)}`,
      });
      return { success: true, data };
    } catch (err: any) {
      return { success: false, error: err.message };
    }
  });

  handleAppIPC('add-query-history', async (event, history) => {
    try {
      const data = await requestEngine({
        method: 'POST',
        path: '/query-history',
        body: history,
      });
      return { success: true, data };
    } catch (err: any) {
      return { success: false, error: err.message };
    }
  });

  startEngineAndApp();
});

app.on('window-all-closed', () => {
  if (process.platform !== 'darwin') {
    app.quit();
  }
});

app.on('activate', () => {
  if (mainWindow === null) {
    createWindow();
  }
});

let engineShutdownPending = false;
app.on('will-quit', (event) => {
  if (cleanedUp || !engineManager) return;
  // Electron does not await async event handlers. Keep the app alive until
  // the engine has finished its bounded remote SSM session cleanup.
  event.preventDefault();
  if (engineShutdownPending) return;
  engineShutdownPending = true;
  abortAllStreams();
  console.log('Stopping Go engine...');
  void engineManager.stop().catch((error) => {
    console.error('Failed to stop Go engine:', error);
  }).finally(() => {
    cleanedUp = true;
    app.quit();
  });
});
