// Package mcp exposes the agent's DB tool registry as an MCP (Model Context
// Protocol) server over stdio, so a local AI CLI (e.g. claude --mcp-config) can
// call the same tools the Direct API path uses. Transport is newline-delimited
// JSON-RPC 2.0 (the MCP stdio convention).
package mcp

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"io"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/smlee/database-local-engine/engine/internal/agent"
	"github.com/smlee/database-local-engine/engine/internal/domain"
	"github.com/smlee/database-local-engine/engine/internal/ports"
)

const protocolVersion = "2024-11-05"
const stdioInputLimit = 8 * 1024 * 1024

type Server struct {
	registry       *agent.Registry
	secrets        []string
	secretProvider func(context.Context) []string
	activity       ports.MCPActivityRepository
	workspaceID    string
	profileID      string
}

func NewServer(reg *agent.Registry) *Server { return &Server{registry: reg} }

// SetActivity enables safe lifecycle/tool records for a profile's stdio
// session. Activity failures never break MCP responses.
func (s *Server) SetActivity(repo ports.MCPActivityRepository, workspaceID, profileID string) {
	s.activity = repo
	s.workspaceID = workspaceID
	s.profileID = profileID
}

func (s *Server) record(ctx context.Context, event, tool, status, message, queryText string, started time.Time) {
	s.recordForProfile(ctx, s.profileID, event, tool, status, message, queryText, started)
}

func (s *Server) recordForProfile(ctx context.Context, profileID, event, tool, status, message, queryText string, started time.Time) {
	s.recordForProfileWithSecrets(ctx, profileID, event, tool, status, message, queryText, started, s.secretValues(ctx))
}

func (s *Server) recordForProfileWithSecrets(ctx context.Context, profileID, event, tool, status, message, queryText string, started time.Time, secrets []string) {
	if s.activity == nil {
		return
	}
	_ = s.activity.Append(ctx, &domain.MCPActivityEvent{
		ID:          uuid.NewString(),
		WorkspaceID: s.workspaceID,
		ProfileID:   profileID,
		Direction:   "inbound",
		Event:       event,
		Tool:        tool,
		Status:      status,
		Error:       domain.SafeMCPError(message),
		QueryText:   agent.Redact(queryText, secrets),
		DurationMs:  time.Since(started).Milliseconds(),
		CreatedAt:   time.Now().UTC(),
	})
}

// SetSecrets configures credential redaction applied to tool results before
// they leave the server. Other row values and diagnostic output such as EXPLAIN
// plans are returned unchanged.
func (s *Server) SetSecrets(secrets []string) {
	s.secrets = secrets
}

// SetSecretProvider refreshes credential redaction values for a dynamic
// profile registry. It is called for each MCP request so newly enabled
// profiles are protected without restarting the client.
func (s *Server) SetSecretProvider(provider func(context.Context) []string) {
	s.secretProvider = provider
}

func (s *Server) secretValues(ctx context.Context) []string {
	if s.secretProvider != nil {
		if secrets := s.secretProvider(ctx); secrets != nil {
			return secrets
		}
	}
	return s.secrets
}

type rpcRequest struct {
	Jsonrpc string           `json:"jsonrpc"`
	ID      *json.RawMessage `json:"id,omitempty"`
	Method  string           `json:"method"`
	Params  json.RawMessage  `json:"params,omitempty"`
}

type rpcError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

type rpcResponse struct {
	Jsonrpc string           `json:"jsonrpc"`
	ID      *json.RawMessage `json:"id,omitempty"`
	Result  any              `json:"result,omitempty"`
	Error   *rpcError        `json:"error,omitempty"`
}

type pendingRPC struct {
	line      []byte
	request   rpcRequest
	cancel    context.CancelFunc
	cancelled bool
}

func rpcID(raw json.RawMessage) string {
	var text string
	if len(raw) > 0 && raw[0] == '"' && json.Unmarshal(raw, &text) == nil {
		return "string:" + text
	}
	return string(raw)
}

func (p *pendingRPC) cancelIfRequested(id string) {
	if p != nil && p.request.Method == "tools/call" && p.request.ID != nil && rpcID(*p.request.ID) == id {
		p.cancelled = true
		if p.cancel != nil {
			p.cancel()
		}
	}
}

// Serve runs until EOF or cancellation, including while input is idle. The
// caller owns the reader and closes it when finished; stdin's blocking OS read
// cannot always be interrupted by File.Close, so reading must not block shutdown.
func (s *Server) Serve(ctx context.Context, in io.Reader, out io.Writer) (serveErr error) {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	defer func() {
		status, message := "success", ""
		if serveErr != nil {
			status, message = "error", serveErr.Error()
		}
		recordCtx, recordCancel := context.WithTimeout(context.WithoutCancel(ctx), time.Second)
		defer recordCancel()
		s.record(recordCtx, "session_ended", "", status, message, "", time.Now())
	}()
	type inputMessage struct {
		line []byte
		err  error
		done bool
	}
	messages := make(chan inputMessage)
	go func() {
		sc := bufio.NewScanner(in)
		sc.Buffer(make([]byte, 0, 64*1024), stdioInputLimit)
		for sc.Scan() {
			// Scanner reuses its buffer; the handler owns this message's bytes.
			msg := inputMessage{line: append([]byte(nil), sc.Bytes()...)}
			select {
			case messages <- msg:
			case <-ctx.Done():
				return
			}
		}
		select {
		case messages <- inputMessage{done: true, err: sc.Err()}:
		case <-ctx.Done():
		}
	}()
	enc := json.NewEncoder(out)
	replies := make(chan *rpcResponse, 1)
	var active *pendingRPC
	var pending []*pendingRPC
	pendingBytes := 0
	input := messages
	stopping := ctx.Done()
	for input != nil || active != nil || len(pending) != 0 {
		if active == nil && len(pending) != 0 {
			request := pending[0]
			pending[0], pending = nil, pending[1:]
			pendingBytes -= len(request.line)
			if request.cancelled || (input == nil && request.request.Method == "tools/call") {
				continue
			}
			callCtx, cancelCall := context.WithCancel(ctx)
			request.cancel = cancelCall
			active = request
			go func() {
				replies <- s.Handle(callCtx, request.line)
			}()
		}
		select {
		case <-stopping:
			// Wait for any active call's database cleanup before the process exits.
			input, pending, stopping = nil, nil, nil
			serveErr = ctx.Err()
		case msg := <-input:
			if msg.done {
				input, serveErr = nil, msg.err
				if active != nil && active.request.Method == "tools/call" {
					active.cancel()
				}
				continue
			}
			if len(msg.line) == 0 {
				continue
			}
			request := &pendingRPC{line: msg.line}
			_ = json.Unmarshal(msg.line, &request.request)
			if request.request.Method == "notifications/cancelled" && request.request.ID == nil {
				var params struct {
					RequestID json.RawMessage `json:"requestId"`
				}
				if json.Unmarshal(request.request.Params, &params) == nil && len(params.RequestID) != 0 {
					id := rpcID(params.RequestID)
					active.cancelIfRequested(id)
					for _, queued := range pending {
						queued.cancelIfRequested(id)
					}
				}
				continue
			}
			pendingBytes += len(msg.line)
			if pendingBytes > stdioInputLimit {
				serveErr = errors.New("MCP stdio request queue is full")
				input, pending, stopping = nil, nil, nil
				cancel()
				continue
			}
			pending = append(pending, request)
		case resp := <-replies:
			discard := active.cancelled || ctx.Err() != nil
			active.cancel()
			active = nil
			if discard || resp == nil {
				continue
			}
			if err := enc.Encode(resp); err != nil {
				return err
			}
		}
	}
	return serveErr
}

// Handle processes one JSON-RPC message and returns the response, or nil for
// notifications (requests without an id). Exposed for unit testing.
func (s *Server) Handle(ctx context.Context, raw []byte) *rpcResponse {
	var req rpcRequest
	if err := json.Unmarshal(raw, &req); err != nil {
		return &rpcResponse{Jsonrpc: "2.0", Error: &rpcError{Code: -32700, Message: "parse error"}}
	}
	if req.ID == nil {
		return nil // notification (e.g. notifications/initialized)
	}
	reply := func(result any) *rpcResponse {
		return &rpcResponse{Jsonrpc: "2.0", ID: req.ID, Result: result}
	}

	switch req.Method {
	case "initialize":
		s.record(ctx, "session_started", "", "success", "", "", time.Now())
		return reply(map[string]any{
			"protocolVersion": protocolVersion,
			"capabilities":    map[string]any{"tools": map[string]any{}},
			"serverInfo":      map[string]any{"name": "rebase", "version": "0.1.0"},
		})

	case "tools/list":
		specs := s.registry.Specs()
		tools := make([]map[string]any, 0, len(specs))
		for _, sp := range specs {
			schema := sp.Schema
			if schema == nil {
				schema = map[string]any{"type": "object", "properties": map[string]any{}}
			}
			tools = append(tools, map[string]any{
				"name":        sp.Name,
				"description": sp.Description,
				"inputSchema": schema,
			})
		}
		return reply(map[string]any{"tools": tools})

	case "tools/call":
		var p struct {
			Name      string         `json:"name"`
			Arguments map[string]any `json:"arguments"`
		}
		_ = json.Unmarshal(req.Params, &p)
		started := time.Now()
		requestSecrets := s.secretValues(ctx)
		queries := make([]string, 0, 1)
		traceCtx := agent.WithQueryRecorder(ctx, func(query string) { queries = append(queries, query) })
		result, err := s.registry.Dispatch(traceCtx, p.Name, p.Arguments)
		queryText := strings.Join(queries, "\n\n")
		profileID := s.profileID
		if profileID == "all" {
			if selected, ok := p.Arguments["connectionId"].(string); ok && selected != "" {
				profileID = selected
			}
		}
		if ctx.Err() == nil {
			requestSecrets = mergeSecrets(requestSecrets, s.secretValues(ctx))
		}
		if err != nil {
			status, message := "error", err.Error()
			if errors.Is(err, context.Canceled) {
				status, message = "cancelled", "클라이언트가 요청을 취소했습니다. "+message
			}
			recordCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), time.Second)
			defer cancel()
			s.recordForProfileWithSecrets(recordCtx, profileID, "tool_call", p.Name, status, message, queryText, started, requestSecrets)
			return reply(map[string]any{
				"content": []map[string]any{{"type": "text", "text": err.Error()}},
				"isError": true,
			})
		}
		s.recordForProfileWithSecrets(ctx, profileID, "tool_call", p.Name, "success", "", queryText, started, requestSecrets)
		b, _ := json.Marshal(result)
		text := agent.Redact(string(b), requestSecrets)
		return reply(map[string]any{
			"content": []map[string]any{{"type": "text", "text": text}},
		})

	default:
		return &rpcResponse{Jsonrpc: "2.0", ID: req.ID, Error: &rpcError{Code: -32601, Message: "method not found: " + req.Method}}
	}
}

func mergeSecrets(first, second []string) []string {
	seen := make(map[string]struct{}, len(first)+len(second))
	merged := make([]string, 0, len(first)+len(second))
	for _, secret := range append(append([]string(nil), first...), second...) {
		if secret == "" {
			continue
		}
		if _, ok := seen[secret]; ok {
			continue
		}
		seen[secret] = struct{}{}
		merged = append(merged, secret)
	}
	return merged
}
