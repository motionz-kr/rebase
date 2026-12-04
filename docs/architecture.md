# Architecture

## 요약

이 프로젝트는 desktop shell, renderer UI, local engine, external adapter를 명확히 분리한다.

```text
Electron Desktop Shell
  -> React Renderer
  -> Go Local Engine
  -> Database / SQLite / OS Keychain
```

핵심 제품 로직은 Go local engine에 둔다. React는 UI 상태와 사용자 상호작용을 담당하고, Electron은 desktop integration과 process lifecycle을 담당한다.

## 전체 구조

```text
apps/
  desktop/
    src/
      main/
      preload/

  renderer/
    src/
      features/
      shared/
      app/

engine/
  cmd/
    app-engine/

  internal/
    domain/
    application/
    ports/
    adapters/
    transport/
    composition/
```

## Dependency Rule

의존성은 항상 안쪽으로 향한다.

```text
Frameworks and Drivers
  -> Interface / Transport / Adapters
  -> Application
  -> Domain
```

금지되는 방향:

- `domain`이 DB driver를 import한다.
- `domain`이 logger, HTTP, SQLite, Redis SDK를 import한다.
- `application`이 MySQL/PostgreSQL/Redis SDK를 직접 호출한다.
- React renderer가 DB에 직접 접속한다.
- Electron main process가 query business rule을 직접 구현한다.

## Electron Desktop Shell

Electron은 desktop shell 역할만 담당한다.

책임:

- application window 생성
- menu, tray, shortcut 관리
- app update 준비
- Go local engine process lifecycle 관리
- OS별 path 관리
- renderer와 local engine 사이의 secure bridge 제공

비책임:

- SQL 실행 정책
- DB driver 호출
- schema introspection
- saved query business rule
- permission rule

## React Renderer

React renderer는 사용자 인터페이스만 담당한다.

책임:

- connection manager UI
- schema explorer UI
- SQL editor UI
- result grid UI
- Redis explorer UI
- settings UI
- optimistic UI state

비책임:

- DB credential 보관
- DB driver 호출
- query policy 판단
- destructive query 최종 허용 판단

## Go Local Engine

Go local engine은 제품의 핵심 application logic을 담당한다.

책임:

- connection profile 관리
- DB connection lifecycle
- schema introspection
- SQL query execution
- Redis key exploration
- saved query 관리
- query history 관리
- local workspace 관리
- permission/policy enforcement
- SQLite metadata 저장
- OS keychain secret 저장

## Engine Layer Structure

```text
engine/internal/domain/
  connection.go
  workspace.go
  query.go
  schema.go
  result.go
  redis.go
  saved_query.go
  policy.go

engine/internal/application/
  connection_service.go
  schema_service.go
  query_service.go
  redis_service.go
  workspace_service.go
  saved_query_service.go
  policy_service.go
  database_discovery_service.go
  mcp_connection_proposal_service.go

engine/internal/ports/
  sql_connector.go
  redis_connector.go
  profile_repository.go
  workspace_repository.go
  saved_query_repository.go
  query_history_repository.go
  migration_repository.go
  secret_store.go
  database_discovery.go
  mcp_connection_proposal.go
  clock.go

engine/internal/adapters/
  mysql/
  postgres/
  redis/
  sqlite/
  keychain/
  discovery/

engine/internal/transport/
  http/
  streaming/

engine/internal/composition/
  container.go
```

## Domain Layer

Domain layer는 순수한 비즈니스 규칙과 모델만 가진다.

예시 책임:

- connection profile validation
- workspace ownership rule
- saved query visibility rule
- query policy rule
- destructive query classification
- Redis key operation rule

Domain layer는 외부 IO를 수행하지 않는다.

## Application Layer

Application layer는 use case orchestration을 담당한다.

예시:

- `CreateConnectionProfile`
- `TestConnection`
- `ListSchemas`
- `ExecuteQuery`
- `CancelQuery`
- `ScanRedisKeys`
- `SaveQuery`
- `RecordQueryHistory`

Application layer는 port interface에만 의존한다.

## Ports

Ports는 application이 외부 세계와 통신하기 위한 interface다.

예시:

```go
type SQLConnector interface {
    TestConnection(ctx context.Context, profile ConnectionProfile) error
    ListDatabases(ctx context.Context, conn ConnectionID) ([]DatabaseInfo, error)
    ListSchemas(ctx context.Context, conn ConnectionID, database string) ([]SchemaInfo, error)
    ListTables(ctx context.Context, conn ConnectionID, ref SchemaRef) ([]TableInfo, error)
    DescribeTable(ctx context.Context, conn ConnectionID, ref TableRef) (TableDescription, error)
    Execute(ctx context.Context, req QueryRequest) (QueryResultStream, error)
    Cancel(ctx context.Context, queryID QueryID) error
}
```

`Cancel`은 공통 이름을 가지지만 adapter별 구현이 다르다. PostgreSQL은 driver의 cancel request 계열 기능을 사용하고, MySQL은 query가 실행 중인 connection을 추적한 뒤 별도 connection에서 kill command를 실행해야 한다. 따라서 engine은 `queryID -> driver session` 매핑을 application 또는 adapter boundary에서 추적한다.

```go
type RedisConnector interface {
    TestConnection(ctx context.Context, profile ConnectionProfile) error
    ScanKeys(ctx context.Context, req RedisScanRequest) (RedisScanResult, error)
    GetKey(ctx context.Context, req RedisGetRequest) (RedisValue, error)
    SetKey(ctx context.Context, req RedisSetRequest) error
    DeleteKey(ctx context.Context, req RedisDeleteRequest) error
}
```

## Adapters

Adapters는 ports의 실제 구현이다.

예시:

- MySQL adapter
- PostgreSQL adapter
- Redis adapter
- SQLite repository
- OS keychain secret store
- future cloud sync adapter
- MCP stdio adapter and external MCP client adapter

Adapter는 외부 SDK와 driver를 import할 수 있다. 이 import는 adapter 바깥으로 새지 않아야 한다.

## Transport

초기 transport는 local HTTP API로 시작한다.

권장 방식:

```text
Electron main starts Go engine
Go engine listens on 127.0.0.1:{random_port}
Go engine requires per-launch auth token
Renderer calls typed preload API
Electron main proxies calls to Go engine
```

Renderer가 local engine token을 직접 다루지 않도록 한다.

### Engine Handshake

Phase 0에서 local engine port handoff를 명시적으로 구현한다.

규칙:

- Electron main process가 launch token과 handshake file path를 engine process argument로 전달한다.
- Go engine은 random port bind 후 handshake file에 `port`, `pid`, `ready`, `startedAt`을 atomic write로 기록한다.
- Electron main process는 handshake file을 읽고 `/health`를 token과 함께 확인한다.
- stdout parsing은 진단 log로만 사용하고 readiness contract로 사용하지 않는다.
- renderer와 preload는 port나 token을 보관하지 않는다.

### Sandbox and Preload Responsibility

Electron renderer는 `nodeIntegration: false`, `contextIsolation: true`, `sandbox: true`를 목표로 한다.

이 전제에서 preload는 Node/HTTP client 역할을 하지 않는다. Preload는 typed IPC wrapper만 제공하고, HTTP 요청과 token 보관은 Electron main process가 담당한다.

### Result Streaming

SQL result 전송은 ADR 0004에 따라 NDJSON streaming으로 시작한다.

규칙:

- 기본 query는 결과 집합별로 row limit을 적용한다. SQL 콘솔에서 한 문장이 여러 결과 집합을 반환하면 독립된 표로 전달한다.
- 대용량 조회는 사용자가 명시적으로 large result fetch를 선택해야 한다.
- engine은 전체 result set을 메모리에 버퍼링하지 않는다.
- renderer grid가 처리하지 못하는 경우 Electron main process와 renderer 사이에서 chunk 단위 backpressure를 적용한다.
- cancellation은 stream close와 driver-specific cancel을 모두 수행한다.

## Query-console sessions and transactions

Each SQL query tab lazily opens an owner-bound, pinned DB connection in both
Auto and Manual mode. Connection lifetime is independent of transaction mode:
session variables, temporary objects, and explicit SQL transactions survive
separate executions in the same tab. Other tabs and schema/analysis requests use
separate connections. Console SELECTs use the same execution path as other SQL;
they are not redirected into the table editor's separate connection.

The shared SQL-session adapter serializes queries and controls. It executes
native transaction SQL on the pinned connection, starts the next Manual
transaction lazily, and lets the database honor authored BEGIN/COMMIT/ROLLBACK,
savepoints, and dialect-specific boundaries. Auto never wraps a user statement
in a new transaction or commits an explicitly opened transaction. The engine
reports transaction state in stream completion/error messages; the renderer
uses that state for controls and pending-work prompts. Stored procedures and
dynamic SQL may change boundaries that cannot be inferred from the authored
statement; the database remains authoritative, and close always attempts a
rollback before releasing the dedicated connection.

Server cancellation IDs and read-only connection settings are initialized once
at session creation. No diagnostic query is inserted between user statements,
preserving ROW_COUNT and similar session-scoped results.

A lost connection (a dropped SSM/SSH/Cloud SQL tunnel, a server-side kill or
restart) is reported explicitly and never hidden by a reconnect inside a run.
Adapters pass a driver-specific classifier to the driver-neutral `sqlsession`
manager (`sql.ErrConnDone` and `driver.ErrBadConn` always count); the session
then reports state `lost` or `lost_transaction`, and every later run on it
fails at once with the same message without touching the dead connection.

- Idle loss (`lost`): the statement that discovered the loss returns a curated
  failure whose result is unknown. The renderer discards the session, so the
  next user-initiated run opens a new session (a new tunnel if needed). A
  multi-statement script stops at the failure and skips the remaining
  statements.
- Loss inside a transaction (`lost_transaction`): the server aborts the
  uncommitted work when the connection closes. Run and Commit keep failing and
  only Rollback is offered; it sends no SQL, discards the session and the
  renderer shows that the transaction was cancelled. The next run opens a new
  session.
- Loss while a commit boundary executes inside an open transaction: the outcome
  is unknown, since the server may have committed before the connection
  dropped. Boundaries are SQL `COMMIT`/`END`/`COMMIT AND CHAIN`, the toolbar
  Commit and, for MySQL, the implicit commits the session already tracks (DDL,
  `LOCK TABLES`, `START TRANSACTION` and any `SET` that mentions `autocommit`
  in any form, e.g. lists, `@@session.autocommit`, any value). The state is `lost`
  (not `lost_transaction`), the message says to verify the data on a new
  connection, and nothing is retried. Any error that ends a boundary statement
  counts, including a user cancellation (the driver closes the socket on
  cancel): the outcome stays uncertain, so when the closed connection is found
  later (next statement or Rollback) it is reported as this commit-unknown loss
  and never as a cancelled transaction. A later successful statement ends the
  uncertainty. Cancelling an ordinary statement is not a loss; if its closed
  connection is found later the transaction really was aborted
  (`lost_transaction`).
- Terminal socket errors (reset, broken pipe, EOF, a closed socket; never
  timeouts or cancellation) count as loss in the MySQL and PostgreSQL
  classifiers, so a tunnel dropping while a large statement is being sent is
  found by that statement.
- A failed statement is never replayed, and a run never reconnects: only a new
  user action opens a new session. Closing a lost session issues no SQL.

An expired session (idle timeout) or an unknown session id still fails
explicitly and is never silently reopened. Stateless query
execution rejects transaction-control SQL because it cannot maintain a
transaction across requests. Atomic table-edit batches retain their own
separate transaction lifecycle.

## Storage

SQLite에는 metadata만 저장한다. 엔진 소유 metadata DB는 WAL 모드와 연결별
5초 busy timeout을 사용하고, 엔진마다 하나의 pooled connection으로 짧은
메타데이터 작업을 직렬화한다. Desktop과 MCP 엔진이 같은 파일을 사용해도
읽기와 쓰기가 불필요하게 충돌하지 않도록 하며, 사용자 DB의 journal/transaction
설정은 변경하지 않는다. 잠금 해소를 위해 사용자 SQL을 재실행하지 않는다.

저장 가능:

- workspace
- connection profile metadata
- `secretRef`
- saved query
- query history
- settings
- sync metadata

저장 금지:

- DB password
- DB access token
- private key
- client certificate private key

Secret은 OS keychain에 저장한다.

SQLite schema 변경은 ADR 0005의 migration 정책을 따른다. 앱 시작 시 migration을 적용하기 전 schema version을 확인하고, migration 실패 시 기존 user data를 덮어쓰지 않는다.

## AWS SSM connection routing

MySQL/PostgreSQL profiles can store `connectionMode: ssm` and non-secret
`ssm` metadata (AWS profile name, region, EC2 instance ID, optional document name
and destination mode). With the default `remote-host` mode, profile host/port
remain the destination DB endpoint; `document` mode uses a custom document's
destination and sends only the engine-allocated `localPortNumber`. Unused host/port
are empty/zero in the form. Both modes still require relational database settings.
Before opening a DB connection, both
SQL adapters call the application's `ConnectionEndpointResolver`; the service
delegates SSM profiles to the `TunnelManager` port. The SSM adapter owns AWS CLI
processes, readiness and loopback endpoint allocation. Composition injects one
manager per engine into UI and MCP connector paths, including introspection,
query sessions and cancellation. Engine shutdown and profile changes clean up
owned process trees and explicitly terminate their remote SSM sessions. The
adapter retains the plugin's SessionId in memory, uses the original AWS route
for bounded cleanup, and also cleans up startup failures and unexpected CLI
exits. No credentials or temporary endpoints are persisted.

MCP stdio engines start their own tunnels on demand and can run independently
of Electron. They share saved routing metadata, not ports or process ownership.
See [SSM connections](ssm-connections.md).

## GCP Cloud SQL connection routing

MySQL/PostgreSQL/SQL Server profiles can store `connectionMode: gcp_cloudsql` and
non-secret `gcpCloudSql` metadata (instance connection name, auth mode, optional
service account key file path, private IP flag, optional proxy path). Host/port
are not used; the profile TLS mode must be none/prefer because the local hop is
plaintext loopback. The same `ConnectionEndpointResolver` / `TunnelManager` port
used for SSM resolves these profiles; the `adapters/cloudsql` manager owns
cloud-sql-proxy processes (argv only, no shell), readiness via
`--run-connection-test` (the proxy is lazy) plus a TCP check, reuse per profile,
restart after exit and cleanup on profile change or engine shutdown. Process-group
helpers are shared with SSM in `adapters/procgroup`. Each engine (desktop and each
MCP stdio engine) owns its own proxy and port. Only key file paths are stored.
See [GCP Cloud SQL connections](gcp-cloudsql-connections.md).

## Future Cloud Architecture

Cloud 기능은 local engine 위에 sync adapter로 추가한다.

```text
Cloud Sync Adapter
  -> WorkspaceService
  -> SavedQueryService
  -> PolicyService
  -> SQLite Repository
```

Cloud 기능이 DB connector를 직접 호출하면 안 된다.

## MCP Architecture

MCP 기능은 application service와 기존 SQL tool registry 위에 얹는다.

```text
External MCP client
  -> local engine HTTP MCP management API
  -> MCP client adapter (stdio / Streamable HTTP)

External AI client
  -> MCP stdio adapter
  -> SQL tool registry
  -> MCP scope + data-exposure policy
  -> SQLConnector

MCP activity repository
  <- session / test / tool-call lifecycle metadata

MCP write proposal repository
  <- pending approval and execution outcome
```

MCP는 DB credential을 직접 소유하지 않는다. credential은 기존 keychain 경계를
유지하고, MCP 요청은 profile MCP 활성화, database/schema/table scope,
read-only/destructive query policy를 통과해야 한다. Scope와 활동 기록은
profile metadata 및 local SQLite activity repository에 저장한다. MCP tool-call의
실행 SQL과 소요 시간은 활동 상세 진단을 위해 기록하되, 등록된 secret은
`[redacted]`로 치환하고 별도의 credential/header 값은 기록하지 않는다.
승인 모드의 write는 별도 proposal 저장소를 거치며, normal engine의
authenticated approval endpoint에서만 SQLConnector로 전달된다.

## SSH connection routing

MySQL/PostgreSQL profiles also accept `connectionMode: ssh` and `SSHConfig` metadata.
An additive v20 migration stores SSH file references in `ssh_config`; no key material
is stored. The connection service delegates tunnel routes to a composite adapter
that dispatches to the existing SSM manager or native SSH manager.
The SSH adapter uses golang.org/x/crypto/ssh, validates host keys against known_hosts,
reads the chosen identity only in engine memory and forwards loopback TCP sockets
through direct-tcpip channels. DB adapters consume the same endpoint resolver and
reject tunnel profiles when the resolver is absent. UI and MCP share this route.
See [SSH connections](ssh-connections.md) for supported authentication and lifecycle.
