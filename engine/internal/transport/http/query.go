package http

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"time"

	"github.com/smlee/database-local-engine/engine/internal/adapters/mysql"
	"github.com/smlee/database-local-engine/engine/internal/adapters/postgres"
	"github.com/smlee/database-local-engine/engine/internal/adapters/sqlite"
	"github.com/smlee/database-local-engine/engine/internal/adapters/sqlserver"
	"github.com/smlee/database-local-engine/engine/internal/adapters/sqlsession"
	"github.com/smlee/database-local-engine/engine/internal/analyzer"
	"github.com/smlee/database-local-engine/engine/internal/application"
	"github.com/smlee/database-local-engine/engine/internal/domain"
	"github.com/smlee/database-local-engine/engine/internal/ports"
)

type QueryHandler struct {
	token              string
	service            *application.ConnectionService
	mysqlConnector     *mysql.MySQLConnector
	postgresConnector  *postgres.PostgreSQLConnector
	sqliteConnector    *sqlite.SQLiteConnector
	sqlserverConnector *sqlserver.SQLServerConnector
}

func NewQueryHandler(token string, service *application.ConnectionService) *QueryHandler {
	return &QueryHandler{
		token:              token,
		service:            service,
		mysqlConnector:     mysql.NewMySQLConnector(service),
		postgresConnector:  postgres.NewPostgreSQLConnector(service),
		sqliteConnector:    sqlite.NewSQLiteConnector(),
		sqlserverConnector: sqlserver.NewSQLServerConnector(service),
	}
}

func (h *QueryHandler) getConnector(driver string) (ports.SQLConnector, error) {
	switch driver {
	case "mysql":
		return h.mysqlConnector, nil
	case "postgres":
		return h.postgresConnector, nil
	case "sqlite":
		return h.sqliteConnector, nil
	case "sqlserver":
		return h.sqlserverConnector, nil
	default:
		return nil, fmtError("unsupported SQL driver for query: " + driver)
	}
}

func (h *QueryHandler) checkToken(r *http.Request) bool {
	reqToken := r.Header.Get("X-App-Engine-Token")
	return validToken(reqToken, h.token)
}

type ExecuteQueryRequest struct {
	ProfileID string `json:"profileId"`
	// Database is the schema/database selected in the SQL editor. Empty keeps
	// the connection profile's default database for backwards compatibility.
	Database string `json:"database"`
	Query    string `json:"query"`
	QueryID  string `json:"queryId"`
	// AllowWrite must be set for any statement that is not confidently
	// read-only; otherwise the engine refuses it (read-only by default).
	AllowWrite bool `json:"allowWrite"`
	// ConfirmDestructive must be set to run a destructive statement
	// (DROP/TRUNCATE/ALTER/GRANT, unqualified DELETE/UPDATE, etc.).
	ConfirmDestructive bool `json:"confirmDestructive"`
	// MaxRows overrides the default streamed-row cap (0 = default).
	MaxRows int `json:"maxRows"`
	// FetchAll disables the row cap entirely (opt-in large fetch, ADR-0004).
	FetchAll bool `json:"fetchAll"`
	// Acknowledged confirms the user saw the safe-mode risk report and chose to
	// force-run a high-risk statement on a production (safe-mode) connection.
	Acknowledged bool   `json:"acknowledged"`
	SessionID    string `json:"sessionId,omitempty"`
}

type QuerySessionRequest struct {
	Action     string `json:"action"`
	ProfileID  string `json:"profileId"`
	Database   string `json:"database"`
	SessionID  string `json:"sessionId"`
	ReadOnly   bool   `json:"readOnly"`
	AutoCommit bool   `json:"autoCommit"`
}

func profileForDatabase(profile domain.ConnectionProfile, database string) domain.ConnectionProfile {
	if database != "" && profile.Driver != "sqlite" {
		profile.Database = database
	}
	return profile
}

// defaultRowLimit caps how many rows a query streams to the renderer unless the
// caller opts into a larger fetch (ADR-0004). Streaming keeps the engine's
// memory bounded, but the renderer still accumulates rows, so we cap by default.
const defaultRowLimit = 1000

// errRowLimitReached is an internal sentinel used to stop streaming once the
// row cap is hit. It is treated as a successful (truncated) result, not a error.
var errRowLimitReached = domain.ErrRowLimitReached

// writeQueryPolicyError emits a structured JSON error the renderer can act on
// (e.g. prompt for write/destructive confirmation) before any stream starts.
func writeQueryPolicyError(w http.ResponseWriter, status int, code, message, verb string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(map[string]any{
		"error": message,
		"code":  code,
		"verb":  verb,
	})
}

type gateInput struct {
	readOnlyProfile    bool
	safeMode           bool
	classReadOnly      bool
	classDestructive   bool
	riskHigh           bool
	allowWrite         bool
	confirmDestructive bool
	acknowledged       bool
}

type gateResult struct {
	status  int
	code    string
	message string
}

// evaluateGate centralises the pre-execution policy decision. An empty code
// means the statement may proceed.
func evaluateGate(in gateInput) gateResult {
	if in.readOnlyProfile && !in.classReadOnly {
		return gateResult{http.StatusForbidden, "read_only_blocked",
			"This connection is read-only. Writes are blocked."}
	}
	if !in.classReadOnly && !in.allowWrite {
		return gateResult{http.StatusForbidden, "read_only_blocked",
			"This statement may modify data and is blocked in read-only mode. Enable write mode to run it."}
	}
	if in.classDestructive && !in.confirmDestructive {
		return gateResult{http.StatusConflict, "confirmation_required",
			"This is a destructive statement. Confirm to run it."}
	}
	if in.safeMode && in.riskHigh && !in.acknowledged {
		return gateResult{http.StatusConflict, "acknowledgement_required",
			"This connection is in safe mode. Review the risk report and acknowledge to run this statement."}
	}
	return gateResult{}
}

type ExecuteBatchRequest struct {
	ProfileID          string   `json:"profileId"`
	Statements         []string `json:"statements"`
	AllowWrite         bool     `json:"allowWrite"`
	ConfirmDestructive bool     `json:"confirmDestructive"`
}

func evaluateBatchStatementGate(
	profile domain.ConnectionProfile,
	stmt string,
	allowWrite bool,
	confirmDestructive bool,
	acknowledged bool,
) gateResult {
	class := domain.ClassifyQuery(stmt)
	report := analyzer.Analyze(stmt, profile.TenantColumnList())
	return evaluateGate(gateInput{
		readOnlyProfile:    profile.ReadOnly,
		safeMode:           profile.SafeMode,
		classReadOnly:      class.ReadOnly,
		classDestructive:   class.Destructive,
		riskHigh:           report.Level == analyzer.RiskHigh,
		allowWrite:         allowWrite,
		confirmDestructive: confirmDestructive,
		acknowledged:       acknowledged,
	})
}

type CancelQueryRequest struct {
	QueryID string `json:"queryId"`
}

func (h *QueryHandler) ExecuteQuery() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
			return
		}
		if !h.checkToken(r) {
			http.Error(w, "Unauthorized", http.StatusUnauthorized)
			return
		}

		var req ExecuteQueryRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		if req.ProfileID == "" || req.Query == "" || req.QueryID == "" {
			http.Error(w, "profileId, query, and queryId are required", http.StatusBadRequest)
			return
		}

		// Fetch the profile first so we know ReadOnly/SafeMode/TenantColumns
		// before the policy gate runs. The gate must execute before any streaming
		// headers are written so we can still return a real 403/409 status.
		profile, password, err := h.service.GetProfile(r.Context(), req.ProfileID)
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}

		// Advisory policy gate (security.md): read-only by default, destructive
		// statements require explicit confirmation; safe-mode connections require
		// acknowledgement for high-risk statements. Runs before streaming starts.
		class := domain.ClassifyQuery(req.Query)
		report := analyzer.Analyze(req.Query, profile.TenantColumnList())
		gate := evaluateGate(gateInput{
			readOnlyProfile:    profile.ReadOnly,
			safeMode:           profile.SafeMode,
			classReadOnly:      class.ReadOnly,
			classDestructive:   class.Destructive,
			riskHigh:           report.Level == analyzer.RiskHigh,
			allowWrite:         req.AllowWrite,
			confirmDestructive: req.ConfirmDestructive,
			acknowledged:       req.Acknowledged,
		})
		if gate.code != "" {
			writeQueryPolicyError(w, gate.status, gate.code, gate.message, class.Verb)
			return
		}
		if req.SessionID == "" && domain.ParseTransactionCommand(req.Query).Action != "" {
			http.Error(w, "Transaction SQL requires a dedicated query-tab session.", http.StatusBadRequest)
			return
		}

		// Schema explorer actions may target a database different from the
		// connection profile's initial database. Keep the profile immutable and
		// apply the selected database only to this query execution.
		executionProfile := profileForDatabase(*profile, req.Database)

		flusher, ok := w.(http.Flusher)
		if !ok {
			http.Error(w, "Streaming unsupported", http.StatusInternalServerError)
			return
		}

		connector, err := h.getConnector(profile.Driver)
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}

		w.Header().Set("Content-Type", "application/x-ndjson")
		w.Header().Set("Transfer-Encoding", "chunked")
		w.WriteHeader(http.StatusOK)
		flusher.Flush()

		// Derive from the request context so a client disconnect (renderer
		// closes the stream / window) also cancels the running query instead
		// of letting it run to completion against a dead socket.
		queryCtx, queryCancel := context.WithCancel(r.Context())
		defer queryCancel()

		// Guarantee the cancellation registry entry is removed even if the
		// connector panics or returns early, preventing a stale-entry leak.
		defer h.service.CancelRegistry.Unregister(req.QueryID)

		// Register session start
		onSessionStart := func(sessionID int64) {
			h.service.CancelRegistry.Register(req.QueryID, &application.CancelInfo{
				SessionID: sessionID,
				ProfileID: req.ProfileID,
				Driver:    profile.Driver,
				CancelFn:  queryCancel,
			})
		}

		// Resolve the row cap: default unless the caller opts into a larger or
		// unlimited fetch.
		limit := defaultRowLimit
		if req.MaxRows > 0 {
			limit = req.MaxRows
		}
		if req.FetchAll {
			limit = 0 // unlimited
		}

		streamed := 0
		truncated := false

		// A new header starts another grid. Carry the previous grid's limit
		// status across the boundary; done carries the final grid's status.
		onHeader := func(columns []string) error {
			meta := map[string]any{
				"type":              "meta",
				"columns":           columns,
				"previousTruncated": truncated,
				"rowLimit":          limit,
			}
			streamed, truncated = 0, false
			data, _ := json.Marshal(meta)
			_, err := fmt.Fprintf(w, "%s\n", data)
			flusher.Flush()
			return err
		}

		// Individual row streaming callback
		onRow := func(row []any) error {
			if limit > 0 && streamed >= limit {
				truncated = true
				return errRowLimitReached // stop delivering rows for this grid
			}
			rowMsg := map[string]any{
				"type": "row",
				"data": row,
			}
			data, _ := json.Marshal(rowMsg)
			_, err := fmt.Fprintf(w, "%s\n", data)
			flusher.Flush()
			streamed++
			return err
		}

		// Read-only by default: forces a read-only DB session unless the caller
		// explicitly enabled writes (defense-in-depth on top of the classifier).
		readOnly := !req.AllowWrite

		// Execute stream
		var rowsAffected int64
		var executeErr error
		transactionState := ""
		if req.SessionID != "" {
			sessionConnector, ok := connector.(ports.QuerySessionConnector)
			if !ok {
				executeErr = fmtError("manual transactions are not supported for this SQL driver")
			} else {
				rowsAffected, executeErr = sessionConnector.ExecuteQuerySessionStream(
					queryCtx, executionProfile, password, req.ProfileID, executionProfile.Database,
					req.SessionID, req.Query, readOnly, onSessionStart, onHeader, onRow,
				)
				transactionState, err = sessionConnector.QuerySessionState(req.ProfileID, req.SessionID)
				if err != nil {
					transactionState = "failed"
				}
			}
		} else {
			rowsAffected, executeErr = connector.ExecuteQueryStream(queryCtx, executionProfile, password, req.Query, readOnly, onSessionStart, onHeader, onRow)
		}

		// Hitting the row cap is a successful, truncated result — not an error.
		if executeErr != nil && !errors.Is(executeErr, errRowLimitReached) {
			errMap := map[string]any{
				"type":      "error",
				"message":   queryErrorMessage(transactionState, executeErr),
				"truncated": truncated,
				"rowLimit":  limit,
			}
			if transactionState != "" {
				errMap["transactionState"] = transactionState
			}
			data, _ := json.Marshal(errMap)
			fmt.Fprintf(w, "%s\n", data)
			flusher.Flush()
			return
		}

		// Send completion status
		doneMap := map[string]any{
			"type":         "done",
			"rowsAffected": rowsAffected,
			"truncated":    truncated,
			"rowLimit":     limit,
		}
		if transactionState != "" {
			doneMap["transactionState"] = transactionState
		}
		data, _ := json.Marshal(doneMap)
		fmt.Fprintf(w, "%s\n", data)
		flusher.Flush()
	})
}

// QuerySession creates, commits, rolls back, or closes a dedicated query-tab
// session. Closing a session always rolls back any uncommitted work.
func (h *QueryHandler) QuerySession() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
			return
		}
		if !h.checkToken(r) {
			http.Error(w, "Unauthorized", http.StatusUnauthorized)
			return
		}
		var req QuerySessionRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		if req.ProfileID == "" {
			http.Error(w, "profileId is required", http.StatusBadRequest)
			return
		}
		profile, password, err := h.service.GetProfile(r.Context(), req.ProfileID)
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		connector, err := h.getConnector(profile.Driver)
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		sessionConnector, ok := connector.(ports.QuerySessionConnector)
		if !ok {
			http.Error(w, "manual transactions are not supported for this SQL driver", http.StatusBadRequest)
			return
		}

		serveSessionControl(r.Context(), w, sessionConnector, *profile, password, req)
	})
}

// serveSessionControl runs one query-session action and writes the response.
//
// Errors keep the plain-text body the desktop main process surfaces verbatim
// (requestEngine rejects with the body as the message). When the session state is
// known, commit/rollback errors also carry it in the X-Transaction-State header so
// a failed COMMIT that discovered a lost connection still reports lost/lost_transaction.
func serveSessionControl(ctx context.Context, w http.ResponseWriter, sessionConnector ports.QuerySessionConnector, profile domain.ConnectionProfile, password string, req QuerySessionRequest) {
	var sessionID string
	var err error
	switch req.Action {
	case "open":
		executionProfile := profileForDatabase(profile, req.Database)
		sessionID, err = sessionConnector.OpenQuerySession(
			ctx, executionProfile, password, req.ProfileID, executionProfile.Database, req.ReadOnly || profile.ReadOnly, req.AutoCommit,
		)
	case "commit":
		err = sessionConnector.CommitQuerySession(ctx, req.ProfileID, req.SessionID)
	case "rollback":
		err = sessionConnector.RollbackQuerySession(ctx, req.ProfileID, req.SessionID)
	case "close":
		err = sessionConnector.CloseQuerySession(req.ProfileID, req.SessionID)
	case "configure":
		err = sessionConnector.SetQuerySessionAutoCommit(req.ProfileID, req.SessionID, req.AutoCommit)
	default:
		http.Error(w, "action must be open, configure, commit, rollback, or close", http.StatusBadRequest)
		return
	}

	// commit/rollback report the resulting state (a rolled-back lost transaction
	// is "lost"; a failed commit may have just discovered the loss).
	transactionState := ""
	if req.Action == "commit" || req.Action == "rollback" {
		if state, stateErr := sessionConnector.QuerySessionState(req.ProfileID, req.SessionID); stateErr == nil {
			transactionState = state
		}
	}
	if err != nil {
		if transactionState != "" {
			w.Header().Set(transactionStateHeader, transactionState)
		}
		http.Error(w, queryErrorMessage(transactionState, err), http.StatusConflict)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(sessionControlResponse(sessionID, transactionState))
}

// transactionStateHeader carries the session state on failed control responses.
const transactionStateHeader = "X-Transaction-State"

// queryErrorMessage shows the curated text instead of the raw driver error once
// the session's connection is lost. The text lives in sqlsession.
func queryErrorMessage(transactionState string, err error) string {
	for _, curated := range []error{sqlsession.ErrCommitOutcomeUnknown, sqlsession.ErrConnectionLostInTransaction, sqlsession.ErrConnectionLost} {
		if errors.Is(err, curated) {
			return curated.Error()
		}
	}
	switch transactionState {
	case sqlsession.StateLost:
		return sqlsession.ErrConnectionLost.Error()
	case sqlsession.StateLostTransaction:
		return sqlsession.ErrConnectionLostInTransaction.Error()
	}
	return err.Error()
}

// sessionControlResponse is the body of a successful query-session action.
// transactionState is set for commit and rollback.
func sessionControlResponse(sessionID, transactionState string) map[string]any {
	body := map[string]any{"success": true, "sessionId": sessionID}
	if transactionState != "" {
		body["transactionState"] = transactionState
	}
	return body
}

func (h *QueryHandler) ExecuteBatch() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
			return
		}
		if !h.checkToken(r) {
			http.Error(w, "Unauthorized", http.StatusUnauthorized)
			return
		}

		var req ExecuteBatchRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		if req.ProfileID == "" || len(req.Statements) == 0 {
			http.Error(w, "profileId and statements are required", http.StatusBadRequest)
			return
		}

		profile, password, err := h.service.GetProfile(r.Context(), req.ProfileID)
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}

		// Per-statement policy gate (each entry is a single statement).
		for _, stmt := range req.Statements {
			class := domain.ClassifyQuery(stmt)
			gate := evaluateBatchStatementGate(*profile, stmt, req.AllowWrite, req.ConfirmDestructive, false)
			if gate.code != "" {
				writeQueryPolicyError(w, gate.status, gate.code, gate.message, class.Verb)
				return
			}
		}

		connector, err := h.getConnector(profile.Driver)
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}

		rowsAffected, failedIndex, execErr := connector.ExecuteBatch(r.Context(), *profile, password, req.Statements)
		resp := map[string]any{
			"ok":           execErr == nil,
			"rowsAffected": rowsAffected,
			"failedIndex":  failedIndex,
		}
		if execErr != nil {
			resp["error"] = execErr.Error()
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(resp)
	})
}

func (h *QueryHandler) CancelQuery() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
			return
		}
		if !h.checkToken(r) {
			http.Error(w, "Unauthorized", http.StatusUnauthorized)
			return
		}

		var req CancelQueryRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		if req.QueryID == "" {
			http.Error(w, "queryId is required", http.StatusBadRequest)
			return
		}

		info, exists := h.service.CancelRegistry.Get(req.QueryID)
		if !exists {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusOK)
			w.Write([]byte(`{"success":true,"message":"query already finished or not found"}`))
			return
		}

		// 1. Trigger Go context cancel
		info.CancelFn()

		// 2. Perform physical DB query cancellation in background
		go func() {
			profile, password, err := h.service.GetProfile(context.Background(), info.ProfileID)
			if err != nil {
				return
			}
			connector, err := h.getConnector(profile.Driver)
			if err != nil {
				return
			}
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			_ = connector.CancelSession(ctx, *profile, password, info.SessionID)
		}()

		// Unregister
		h.service.CancelRegistry.Unregister(req.QueryID)

		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		w.Write([]byte(`{"success":true}`))
	})
}
