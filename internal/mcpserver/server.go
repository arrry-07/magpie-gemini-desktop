package mcpserver

import (
	"crypto/subtle"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"

	"github.com/arrry-07/magpie-gemini-desktop/internal/config"
	"github.com/arrry-07/magpie-gemini-desktop/internal/task"
)

// StatusProvider 向 gemini_status 提供脱敏状态摘要（查不到额度时必须返回 "unknown"，绝不返回 0）。
type StatusProvider func() map[string]any

// Server 提供仅监听 127.0.0.1 的 MCP JSON-RPC 2.0 服务（NFR-01）。
type Server struct {
	Port     int
	APIToken string
	Cfg      *config.Config
	Engine   *task.Engine
	StatusFn StatusProvider
}

type rpcRequest struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      any             `json:"id"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params"`
}

type rpcResponse struct {
	JSONRPC string    `json:"jsonrpc"`
	ID      any       `json:"id"`
	Result  any       `json:"result,omitempty"`
	Error   *rpcError `json:"error,omitempty"`
}

type rpcError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

// Handler 返回带 Host、Origin 与常时 Bearer 密钥校验的 HTTP Handler。
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/mcp", s.handleMCP)
	return mux
}

func (s *Server) checkHost(host string) bool {
	h := strings.ToLower(strings.TrimSpace(host))
	allowed := []string{
		fmt.Sprintf("127.0.0.1:%d", s.Port),
		fmt.Sprintf("localhost:%d", s.Port),
		"127.0.0.1",
		"localhost",
	}
	for _, a := range allowed {
		if h == a {
			return true
		}
	}
	return false
}

func (s *Server) checkAuth(r *http.Request) bool {
	if s.APIToken == "" {
		return false
	}
	const prefix = "Bearer "
	hdr := r.Header.Get("Authorization")
	if !strings.HasPrefix(hdr, prefix) {
		return false
	}
	got := strings.TrimPrefix(hdr, prefix)
	return subtle.ConstantTimeCompare([]byte(got), []byte(s.APIToken)) == 1
}

func (s *Server) handleMCP(w http.ResponseWriter, r *http.Request) {
	if !s.checkHost(r.Host) {
		http.Error(w, "invalid host header", http.StatusForbidden)
		return
	}
	if origin := r.Header.Get("Origin"); origin != "" {
		http.Error(w, "cross-origin request denied", http.StatusForbidden)
		return
	}
	if !s.checkAuth(r) {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}

	var req rpcRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1024*1024)).Decode(&req); err != nil {
		writeRPC(w, rpcResponse{JSONRPC: "2.0", Error: &rpcError{Code: -32700, Message: "invalid json"}})
		return
	}
	switch req.Method {
	case "initialize":
		writeRPC(w, rpcResponse{
			JSONRPC: "2.0",
			ID:      req.ID,
			Result: map[string]any{
				"protocolVersion": "2024-11-05",
				"serverInfo":      map[string]any{"name": "magpie-gemini-desktop", "version": "0.1.0-mvp"},
				"capabilities":    map[string]any{"tools": map[string]any{}},
			},
		})
	case "tools/list":
		writeRPC(w, rpcResponse{JSONRPC: "2.0", ID: req.ID, Result: map[string]any{"tools": toolDefinitions()}})
	case "tools/call":
		var params struct {
			Name      string         `json:"name"`
			Arguments map[string]any `json:"arguments"`
		}
		if err := json.Unmarshal(req.Params, &params); err != nil {
			writeRPC(w, rpcResponse{JSONRPC: "2.0", ID: req.ID, Error: &rpcError{Code: -32602, Message: "invalid params"}})
			return
		}
		res, isErr := s.callTool(params.Name, params.Arguments)
		payload, _ := json.Marshal(res)
		writeRPC(w, rpcResponse{
			JSONRPC: "2.0",
			ID:      req.ID,
			Result: map[string]any{
				"content": []map[string]any{{"type": "text", "text": string(payload)}},
				"isError": isErr,
			},
		})
	default:
		writeRPC(w, rpcResponse{JSONRPC: "2.0", ID: req.ID, Error: &rpcError{Code: -32601, Message: "method not found"}})
	}
}

func (s *Server) callTool(name string, args map[string]any) (any, bool) {
	switch name {
	case "gemini_task_start":
		prompt, _ := args["prompt"].(string)
		folder, _ := args["folder"].(string)
		mode, _ := args["mode"].(string)
		model, _ := args["model"].(string)
		rec, err := s.Engine.Start(prompt, folder, mode, model)
		if err != nil {
			return map[string]any{"error": err.Error()}, true
		}
		return map[string]any{"task_id": rec.ID, "status": rec.Status}, false

	case "gemini_task_wait":
		taskID, _ := args["task_id"].(string)
		waitSec := 30
		if v, ok := args["wait_seconds"].(float64); ok {
			waitSec = int(v)
		}
		rec, err := s.Engine.Wait(taskID, waitSec)
		if err != nil {
			return map[string]any{"error": err.Error()}, true
		}
		return rec, false

	case "gemini_task_cancel":
		taskID, _ := args["task_id"].(string)
		rec, err := s.Engine.Cancel(taskID)
		if err != nil {
			return map[string]any{"error": err.Error()}, true
		}
		return map[string]any{"task_id": rec.ID, "status": rec.Status}, false

	case "gemini_folders":
		return map[string]any{"folders": s.Cfg.Folders}, false

	case "gemini_status":
		if s.StatusFn != nil {
			return s.StatusFn(), false
		}
		return map[string]any{
			"logged_in":   false,
			"active_task": s.Engine.ActiveTaskID(),
			"quota":       "unknown",
		}, false

	default:
		return map[string]any{"error": "unknown tool: " + name}, true
	}
}

func toolDefinitions() []map[string]any {
	return []map[string]any{
		{
			"name":        "gemini_task_start",
			"description": "Start a local-folder task on Gemini desktop channel (non-blocking).",
			"inputSchema": map[string]any{
				"type": "object",
				"properties": map[string]any{
					"prompt": map[string]any{"type": "string"},
					"folder": map[string]any{"type": "string"},
					"mode":   map[string]any{"type": "string", "enum": []string{"ro", "rw"}},
					"model":  map[string]any{"type": "string"},
				},
				"required": []string{"prompt", "folder"},
			},
		},
		{
			"name":        "gemini_task_wait",
			"description": "Wait for a task (capped at 45s) and return status, reply, changes manifest, and denied calls.",
			"inputSchema": map[string]any{
				"type": "object",
				"properties": map[string]any{
					"task_id":      map[string]any{"type": "string"},
					"wait_seconds": map[string]any{"type": "integer", "maximum": 45},
				},
				"required": []string{"task_id"},
			},
		},
		{
			"name":        "gemini_task_cancel",
			"description": "Cancel a running task so no further writes execute.",
			"inputSchema": map[string]any{
				"type":       "object",
				"properties": map[string]any{"task_id": map[string]any{"type": "string"}},
				"required":   []string{"task_id"},
			},
		},
		{
			"name":        "gemini_folders",
			"description": "List user-authorized folders and modes.",
			"inputSchema": map[string]any{"type": "object", "properties": map[string]any{}},
		},
		{
			"name":        "gemini_status",
			"description": "Return login status, connection state, active task, and quota ratio (or unknown).",
			"inputSchema": map[string]any{"type": "object", "properties": map[string]any{}},
		},
	}
}

func writeRPC(w http.ResponseWriter, resp rpcResponse) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(resp)
}
