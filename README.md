<div align="center">

# Rebase

**A fast, local-first desktop database manager for MySQL, PostgreSQL, SQL Server, SQLite, Redis & MongoDB.**

Browse schemas, write SQL with autocomplete, and edit data inline — with a
**safe execution mode** that analyzes risky statements before they run and a
read-only **AI assistant**. Backed by a Go query engine that streams results to a
keyboard-friendly Electron UI.

![Rebase](docs/screenshot.png)

</div>

---

## ✨ Features

**Connections**
- Six engines: **MySQL · PostgreSQL · SQL Server · SQLite · Redis · MongoDB**
- SQLite opens a local file (native file picker); MongoDB connects via host/port or a full connection URI
- TLS modes; passwords stored in the OS keychain (never in plaintext)
- Per-connection **read-only** and **safe mode (production DB)** flags

**Safe execution mode** 🆕
- Detects risky statements before they run — `UPDATE`/`DELETE` without `WHERE`, `TRUNCATE`, `DROP`, `ALTER`, and missing tenant-scope conditions (e.g. `hospitalId`)
- Shows the **expected affected-row count**, a **SELECT preview** of the targeted rows, and generates **Rollback SQL** from a before-image snapshot
- On a safe-mode connection, high-risk statements are hard-blocked until you explicitly acknowledge — the engine enforces this server-side, so the gate can't be bypassed

![Safe execution mode — a risky DELETE is intercepted with its risk level, affected-row count, missing tenant-scope warning, SELECT preview, and generated Rollback SQL](docs/safe-execution-mode.png)

**Schema explorer**
- Tables, views, indexes, and foreign keys; **resizable sidebar** (drag to resize, double-click to reset)
- Create / alter tables, manage indexes, view DDL — all from the context menu
- **Hide/show tables** — pick which tables appear in the tree (per connection, persisted)
- **Read-only ER diagram** — visualize tables and foreign-key relationships, with search, highlight, and click-through to data; export to PNG / SVG / SQL / Mermaid / DBML

**SQL editor**
- Monaco editor with schema-aware autocomplete and one-click formatting
- `EXPLAIN`, multi-statement scripts (one result tab each), **saved queries**, and **query history**
- Streaming results with a row cap (opt-in "fetch all")

**Result grid**
- Sort, per-column filter chips, export (CSV / JSON / TSV)
- Full keyboard navigation, **pin/freeze columns**, **resize column widths** (persisted) and **drag to reorder**, copy selection
- One-click **"recent 500 rows"** from any table

**Editable data**
- Inline cell editing, add / delete rows, **transactional save** (all-or-nothing)
- **⌘/Ctrl+Enter to submit** pending edits (DataGrip-style)
- Execution status bar — last statement, time, and rows affected (click to expand)

**MongoDB** 🆕
- Collection explorer with document browsing and pagination
- View, edit, insert, and delete documents (CRUD) with Extended JSON
- **mongosh-style** read queries (`find` / `aggregate` / `count`), index manager, and schema inference

**Redis**
- Keyspace explorer with pattern scan, live key count, and DB-index selection
- Value inspector for all types; **edit** string values, set/clear TTL, rename, and delete (with a confirm gate)
- **Command console** — run any Redis command with history, inline errors, and a guard on destructive commands

**AI assistant & MCP** 🆕
- Built-in **read-only** natural-language assistant that explores your schema and runs safe read queries to answer questions (across SQL, Redis, and MongoDB)
- Optional **MCP server** to expose a connection to external AI clients — see [`docs/mcp-server.md`](docs/mcp-server.md)

**More** — CSV import, foreign-key navigation, `EXPLAIN` plans, **light / dark / system themes**, and in-app auto-update.

## ⌨️ Keyboard shortcuts

| Shortcut | Action |
| --- | --- |
| `⌘/Ctrl` + `Enter` | Run query (editor) · submit pending edits (table) |
| `⌘/Ctrl` + `Alt` + `L` | Format SQL |
| `Double-click` / `Enter` | Edit the focused cell |
| `Tab` · `↑ ↓ ← →` | Move between cells |
| `⌘/Ctrl` + `C` | Copy the selection |

## 🧱 Architecture

A pnpm monorepo with a clear split between the UI shell, the renderer, and the engine:

```
rebase/
├── apps/
│   ├── desktop/     Electron main + preload — spawns & supervises the engine
│   └── renderer/    React 19 + Vite UI (Monaco editor, grids)
├── engine/          Go local engine — Clean Architecture
│   └── internal/    domain · application · ports · adapters · transport/http
└── docs/            Architecture notes, ADRs, specs & plans
```

- **Electron 45** desktop shell; the renderer talks to the engine only through a
  preload IPC bridge.
- **Go 1.25** engine exposes a localhost HTTP API and streams query rows (NDJSON).
  Drivers live behind ports — `SQLConnector` (MySQL/PostgreSQL/SQL Server/SQLite),
  `RedisConnector`, and `MongoConnector` — so adding a database means adding an
  adapter, not touching the UI.
- Risk analysis for safe execution mode is a pure engine package
  (`engine/internal/analyzer`); the execution policy gate is enforced in the
  engine, never the renderer.
- Connection profiles persist in a local SQLite store; secrets go to the OS keychain.

> Layering, policies, and testing rules are documented in
> [`AGENTS.md`](AGENTS.md) and [`docs/`](docs/).

## 🚀 Getting started

**Prerequisites:** Node 24 LTS (via nvm), pnpm 8.15.9, Go 1.25+.
Rebase desktop releases target macOS 13+ on Apple Silicon and Windows x64.

```bash
pnpm install
pnpm dev          # starts the Vite renderer + Electron (which spawns the Go engine)
```

## 🧪 Testing

```bash
pnpm --filter renderer test      # renderer unit tests (vitest)
cd engine && go test ./...       # engine unit tests
go test -tags=integration ./...  # engine integration tests (need local DBs)
pnpm --filter desktop test:e2e   # Playwright Electron E2E (auto-skips if no local MySQL)
```

Every feature is built test-first where there is pure logic, then verified by
actually driving the running app (Playwright / CDP) — see `AGENTS.md`.

## 📦 Building for production

```bash
pnpm build                                   # engine + renderer + desktop
cd apps/desktop \
  && CSC_IDENTITY_AUTO_DISCOVERY=false pnpm exec electron-builder --mac
# → apps/desktop/release/Rebase-<version>-arm64.dmg
```

The automated release workflow publishes the macOS zip independently from the
DMG so a transient `hdiutil` failure does not remove the updater-compatible
zip from the release. The DMG is still retried and published when available.

Use `--win` (or `--linux`) to package other targets; CI builds macOS and Windows
installers for every release. The unsigned macOS build runs locally (ad-hoc
signed). To distribute to other Macs either:

- **Personal / internal:** recipients clear the quarantine flag once —
  `xattr -cr /Applications/Rebase.app` — or use *System Settings → Privacy &
  Security → Open Anyway*; or
- **Public:** sign with an Apple **Developer ID Application** certificate and
  notarize (`electron-builder` does this automatically once the cert is in the
  keychain and notarization credentials are set).

## 📚 Documentation

| Doc | What's inside |
| --- | --- |
| [`AGENTS.md`](AGENTS.md) | Working rules — TDD, Clean Architecture, live-verification |
| [`docs/architecture.md`](docs/architecture.md) | System architecture |
| [`docs/development-principles.md`](docs/development-principles.md) | Layer rules & conventions |
| [`docs/testing-strategy.md`](docs/testing-strategy.md) | Test layers (unit → E2E) |
| [`docs/security.md`](docs/security.md) | Secret handling & query policy |
| [`docs/er-diagram.md`](docs/er-diagram.md) | Read-only ER / schema diagram |
| [`docs/mcp-server.md`](docs/mcp-server.md) | Expose your DB to external AI clients over MCP |
| [`docs/auto-update.md`](docs/auto-update.md) | Releases & in-app auto-update |
| [`docs/adr/`](docs/adr/) | Architecture decision records |

## 🤝 Contributing

Contributions are welcome! Please read [`CONTRIBUTING.md`](CONTRIBUTING.md) for
the dev setup, test commands, and our **Conventional Commits** requirement
(releases are generated from commit history). By participating you agree to the
[Code of Conduct](CODE_OF_CONDUCT.md). To report a vulnerability, see
[`SECURITY.md`](SECURITY.md).

## 📦 Releases

Versioning and installers are fully automated via [release-please]: merging the
auto-generated **Release PR** cuts the version, tag, GitHub Release, and the
macOS/Windows installers. See [`docs/auto-update.md`](docs/auto-update.md).

[release-please]: https://github.com/googleapis/release-please

### macOS first launch

Rebase is distributed **unsigned** (no paid Apple Developer ID — it's a free,
open-source app), so macOS Gatekeeper quarantines the download and may say
*"Rebase is damaged and can't be opened."* That's the quarantine flag, not a
real problem. Clear it once, either way:

- **Finder:** right-click `Rebase.app` → **Open** → **Open** again, or
- **Terminal:**
  ```bash
  xattr -cr /Applications/Rebase.app
  ```

After that the app launches normally and auto-updates as usual.

## 📄 License

[MIT](LICENSE) © motionz-kr
