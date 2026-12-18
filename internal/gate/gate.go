package gate

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"strings"
	"sync"

	"github.com/arrry-07/magpie-gemini-desktop/internal/backup"
	"github.com/arrry-07/magpie-gemini-desktop/internal/config"
	"github.com/arrry-07/magpie-gemini-desktop/internal/fsx"
	"github.com/arrry-07/magpie-gemini-desktop/internal/proto"
	"github.com/arrry-07/magpie-gemini-desktop/internal/remote"
)

const maxCachedResults = 256

type cachedCall struct {
	reqHash string
	res     remote.ToolResult
}

func callRequestHash(tool string, args map[string]any) string {
	raw, _ := json.Marshal(args)
	sum := sha256.Sum256(append([]byte(tool+"\x00"), raw...))
	return hex.EncodeToString(sum[:16])
}

// TaskBinding 表示当前正在运行的一个任务会话及其授权范围。
type TaskBinding struct {
	TaskID         string
	ConversationID string
	Mode           string // "ro" 或 "rw"
	Exec           *fsx.Executor
	Backup         *backup.Manager

	mu          sync.Mutex
	closed      bool
	readSHAs    map[string]string
	results     map[string]cachedCall // M2-3: 幂等去重，绑定 call.ID + 请求摘要
	resultOrder []string
}

func (b *TaskBinding) cachedResultLocked(callID, reqHash string) (res remote.ToolResult, dup bool, conflict bool) {
	if callID == "" || b.results == nil {
		return remote.ToolResult{}, false, false
	}
	c, ok := b.results[callID]
	if !ok {
		return remote.ToolResult{}, false, false
	}
	if c.reqHash != reqHash {
		return remote.ToolResult{}, false, true
	}
	return c.res, true, false
}

func (b *TaskBinding) storeResultLocked(callID, reqHash string, res remote.ToolResult) {
	if callID == "" {
		return
	}
	if b.results == nil {
		b.results = make(map[string]cachedCall)
	}
	if _, exists := b.results[callID]; !exists {
		if len(b.resultOrder) >= maxCachedResults {
			evict := b.resultOrder[0]
			b.resultOrder = b.resultOrder[1:]
			delete(b.results, evict)
		}
		b.resultOrder = append(b.resultOrder, callID)
	}
	b.results[callID] = cachedCall{reqHash: reqHash, res: res}
}

func (b *TaskBinding) recordReadLocked(relPath, sha string) {
	if b.readSHAs == nil {
		b.readSHAs = make(map[string]string)
	}
	b.readSHAs[strings.ToLower(relPath)] = sha
}

func (b *TaskBinding) recordRead(relPath, sha string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.recordReadLocked(relPath, sha)
}

func (b *TaskBinding) lastReadSHALocked(relPath string) string {
	return b.readSHAs[strings.ToLower(relPath)]
}

func (b *TaskBinding) isClosed() bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.closed
}

func (b *TaskBinding) closeBinding() {
	b.mu.Lock()
	b.closed = true
	b.mu.Unlock()
}

// Gate 实现 remote.ToolHandler，集中执行来源校验、授权检查、敏感文件与指纹锁（架构 §5.2）。
type Gate struct {
	mu       sync.RWMutex
	byConvID map[string]*TaskBinding
	byTaskID map[string]*TaskBinding
}

// New 创建一个空的 Gate 实例。
func New() *Gate {
	return &Gate{
		byConvID: make(map[string]*TaskBinding),
		byTaskID: make(map[string]*TaskBinding),
	}
}

// Declarations 返回 v0.1 开放给 Gemini 的 6 个纯文件工具声明（无命令执行、删除、移动或授权变更）。
func (g *Gate) Declarations() []proto.FunctionDecl {
	return []proto.FunctionDecl{
		{
			Name:        "list_dir",
			Description: "List files and directories inside the authorized folder.",
			Parameters: &proto.SchemaDef{
				Type:       proto.TypeObject,
				Properties: map[string]*proto.SchemaDef{"path": {Type: proto.TypeString}},
			},
		},
		{
			Name:        "read_file",
			Description: "Read a UTF-8/UTF-16 text file inside the authorized folder.",
			Parameters: &proto.SchemaDef{
				Type:       proto.TypeObject,
				Properties: map[string]*proto.SchemaDef{"path": {Type: proto.TypeString}},
				Required:   []string{"path"},
			},
		},
		{
			Name:        "find_files",
			Description: "Find files by name substring or glob inside the authorized folder.",
			Parameters: &proto.SchemaDef{
				Type:       proto.TypeObject,
				Properties: map[string]*proto.SchemaDef{"pattern": {Type: proto.TypeString}},
			},
		},
		{
			Name:        "search_text",
			Description: "Search literal text across readable files inside the authorized folder.",
			Parameters: &proto.SchemaDef{
				Type:       proto.TypeObject,
				Properties: map[string]*proto.SchemaDef{"query": {Type: proto.TypeString}},
				Required:   []string{"query"},
			},
		},
		{
			Name:        "write_file",
			Description: "Create a new file or overwrite an already-read text file (with backup).",
			Parameters: &proto.SchemaDef{
				Type: proto.TypeObject,
				Properties: map[string]*proto.SchemaDef{
					"path":    {Type: proto.TypeString},
					"content": {Type: proto.TypeString},
				},
				Required: []string{"path", "content"},
			},
		},
		{
			Name:        "replace_text",
			Description: "Replace a unique text snippet inside an already-read text file (with backup).",
			Parameters: &proto.SchemaDef{
				Type: proto.TypeObject,
				Properties: map[string]*proto.SchemaDef{
					"path":     {Type: proto.TypeString},
					"old_text": {Type: proto.TypeString},
					"new_text": {Type: proto.TypeString},
				},
				Required: []string{"path", "old_text", "new_text"},
			},
		},
	}
}

// Register 绑定正在运行的任务与其云端对话 ID。
func (g *Gate) Register(b *TaskBinding) {
	if b == nil {
		return
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	if b.TaskID != "" {
		g.byTaskID[b.TaskID] = b
	}
	if b.ConversationID != "" {
		g.byConvID[b.ConversationID] = b
	}
}

// BindConversation 在 ProcessQuery 返回对话 ID 后补充绑定。
func (g *Gate) BindConversation(taskID, convID string) {
	if taskID == "" || convID == "" {
		return
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	if b, ok := g.byTaskID[taskID]; ok {
		b.ConversationID = convID
		g.byConvID[convID] = b
	}
}

// Revoke 立即关闭任务绑定，确保取消或结束后不再执行任何新写入（FR-32）。
func (g *Gate) Revoke(taskID string) {
	g.mu.Lock()
	defer g.mu.Unlock()
	b, ok := g.byTaskID[taskID]
	if !ok {
		return
	}
	b.closeBinding()
	delete(g.byTaskID, taskID)
	if b.ConversationID != "" {
		delete(g.byConvID, b.ConversationID)
	}
}

// Handle 严格执行来源校验 → 工具白名单 → 只读/读写模式 → fsx/backup → 审计记录。
func (g *Gate) Handle(ctx context.Context, call remote.ToolCall) remote.ToolResult {
	res := remote.ToolResult{ID: call.ID, Name: call.Name}
	if ctx.Err() != nil {
		res.Error = "task_cancelled"
		return res
	}
	tool := strings.TrimPrefix(call.Name, "client:")
	rawPath, _ := call.Args["path"].(string)

	// 1. 来源检查（FR-35）：拒绝任何非本机正在运行的对话调用。
	g.mu.RLock()
	binding, ok := g.byConvID[call.ConversationID]
	g.mu.RUnlock()
	if !ok || binding == nil || binding.isClosed() {
		res.Error = "conversation_not_allowed"
		return res
	}

	auditDeny := func(code, msg string) remote.ToolResult {
		_ = binding.Backup.AppendAudit(backup.AuditEntry{
			Tool:      tool,
			Path:      rawPath,
			Action:    "denied",
			Allowed:   false,
			ErrorCode: code,
			Error:     msg,
		})
		res.Error = code + ": " + msg
		return res
	}

	// 2. 工具白名单：v0.1 严禁命令执行、删除、移动、授权变更。
	switch tool {
	case "list_dir":
		entries, err := binding.Exec.ListDir(rawPath)
		if err != nil {
			return auditDeny(errCodeOf(err), err.Error())
		}
		_ = binding.Backup.AppendAudit(backup.AuditEntry{Tool: tool, Path: rawPath, Action: "list", Allowed: true})
		res.Response = map[string]any{"entries": entries}
		return res

	case "read_file":
		rr, err := binding.Exec.ReadFile(rawPath)
		if err != nil {
			return auditDeny(errCodeOf(err), err.Error())
		}
		binding.recordRead(rr.Path, rr.SHA256)
		_ = binding.Backup.AppendAudit(backup.AuditEntry{Tool: tool, Path: rr.Path, Action: "read", SHA256Before: rr.SHA256, Allowed: true})
		res.Response = map[string]any{"path": rr.Path, "content": rr.Content, "sha256": rr.SHA256}
		return res

	case "find_files":
		pat, _ := call.Args["pattern"].(string)
		files, err := binding.Exec.FindFiles(pat, 100)
		if err != nil {
			return auditDeny(errCodeOf(err), err.Error())
		}
		_ = binding.Backup.AppendAudit(backup.AuditEntry{Tool: tool, Path: pat, Action: "find", Allowed: true})
		res.Response = map[string]any{"files": files}
		return res

	case "search_text":
		q, _ := call.Args["query"].(string)
		hits, err := binding.Exec.SearchText(q, 50)
		if err != nil {
			return auditDeny(errCodeOf(err), err.Error())
		}
		_ = binding.Backup.AppendAudit(backup.AuditEntry{Tool: tool, Path: q, Action: "search", Allowed: true})
		hitList := make([]map[string]any, 0, len(hits))
		for _, h := range hits {
			hitList = append(hitList, map[string]any{"path": h.Path, "line": h.Line, "text": h.Text})
		}
		res.Response = map[string]any{"hits": hitList}
		return res

	case "write_file":
		if binding.Mode != config.ModeReadWrite {
			return auditDeny("folder_read_only", "当前任务或文件夹为只读模式")
		}
		content, ok := call.Args["content"].(string)
		if !ok {
			return auditDeny("invalid_args", "缺少字符串参数 content")
		}
		// 持有 binding.mu 覆盖 closed 检查、call.ID+参数摘要幂等去重到磁盘写入与审计，避免 Cancel/Revoke 后竞态落盘（FR-32 / NFR-05）。
		reqHash := callRequestHash(tool, call.Args)
		binding.mu.Lock()
		if cached, dup, conflict := binding.cachedResultLocked(call.ID, reqHash); dup {
			binding.mu.Unlock()
			return cached
		} else if conflict {
			binding.mu.Unlock()
			return auditDeny("idempotency_conflict", "同一 call.ID 被复用于不同工具或参数")
		}
		if ctx.Err() != nil || binding.closed {
			binding.mu.Unlock()
			return auditDeny("task_cancelled", "任务已取消，不再执行写入")
		}
		expected := binding.lastReadSHALocked(rawPath)
		wr, err := binding.Exec.WriteFile(rawPath, content, expected, binding.Backup.SaveBackup)
		if err != nil {
			binding.mu.Unlock()
			return auditDeny(errCodeOf(err), err.Error())
		}
		binding.recordReadLocked(wr.Path, wr.SHA256After)
		_ = binding.Backup.AppendAudit(backup.AuditEntry{
			Tool:         tool,
			Path:         wr.Path,
			Action:       wr.Action,
			SHA256Before: wr.SHA256Before,
			SHA256After:  wr.SHA256After,
			Backup:       wr.Backup,
			BackupKey:    wr.BackupKey,
			Allowed:      true,
		})
		res.Response = map[string]any{"ok": true, "path": wr.Path, "action": wr.Action, "sha256": wr.SHA256After, "backup": wr.Backup}
		binding.storeResultLocked(call.ID, reqHash, res)
		binding.mu.Unlock()
		return res

	case "replace_text":
		if binding.Mode != config.ModeReadWrite {
			return auditDeny("folder_read_only", "当前任务或文件夹为只读模式")
		}
		oldText, ok1 := call.Args["old_text"].(string)
		newText, ok2 := call.Args["new_text"].(string)
		if !ok1 || !ok2 {
			return auditDeny("invalid_args", "缺少 old_text 或 new_text 参数")
		}
		// 持有 binding.mu 覆盖 closed 检查、call.ID+参数摘要幂等去重到磁盘替换与审计，避免 Cancel/Revoke 后竞态落盘（FR-32 / NFR-05）。
		reqHash := callRequestHash(tool, call.Args)
		binding.mu.Lock()
		if cached, dup, conflict := binding.cachedResultLocked(call.ID, reqHash); dup {
			binding.mu.Unlock()
			return cached
		} else if conflict {
			binding.mu.Unlock()
			return auditDeny("idempotency_conflict", "同一 call.ID 被复用于不同工具或参数")
		}
		if ctx.Err() != nil || binding.closed {
			binding.mu.Unlock()
			return auditDeny("task_cancelled", "任务已取消，不再执行写入")
		}
		expected := binding.lastReadSHALocked(rawPath)
		wr, err := binding.Exec.ReplaceText(rawPath, oldText, newText, expected, binding.Backup.SaveBackup)
		if err != nil {
			binding.mu.Unlock()
			return auditDeny(errCodeOf(err), err.Error())
		}
		binding.recordReadLocked(wr.Path, wr.SHA256After)
		_ = binding.Backup.AppendAudit(backup.AuditEntry{
			Tool:         tool,
			Path:         wr.Path,
			Action:       wr.Action,
			SHA256Before: wr.SHA256Before,
			SHA256After:  wr.SHA256After,
			Backup:       wr.Backup,
			BackupKey:    wr.BackupKey,
			Allowed:      true,
		})
		res.Response = map[string]any{"ok": true, "path": wr.Path, "action": wr.Action, "sha256": wr.SHA256After, "backup": wr.Backup}
		binding.storeResultLocked(call.ID, reqHash, res)
		binding.mu.Unlock()
		return res

	default:
		return auditDeny("tool_disabled", "v0.1 未开放该工具")
	}
}

func errCodeOf(err error) string {
	var fe *fsx.Error
	if errors.As(err, &fe) && fe.Code != "" {
		return fe.Code
	}
	return "io_error"
}
