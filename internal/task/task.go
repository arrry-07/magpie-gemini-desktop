package task

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/arrry-07/magpie-gemini-desktop/internal/backup"
	"github.com/arrry-07/magpie-gemini-desktop/internal/config"
	"github.com/arrry-07/magpie-gemini-desktop/internal/fsx"
	"github.com/arrry-07/magpie-gemini-desktop/internal/gate"
)

// Status 表示任务生命周期状态（架构 §5.3）。
type Status string

const (
	StatusQueued    Status = "queued"
	StatusRunning   Status = "running"
	StatusSucceeded Status = "succeeded"
	StatusFailed    Status = "failed"
	StatusCancelled Status = "cancelled"
	StatusTimedOut  Status = "timed_out"
)

func (s Status) Terminal() bool {
	return s == StatusSucceeded || s == StatusFailed || s == StatusCancelled || s == StatusTimedOut
}

// Record 保存在 <stateDir>\tasks\<id>\task.json。
type Record struct {
	ID             string               `json:"task_id"`
	Status         Status               `json:"status"`
	Prompt         string               `json:"prompt"`
	FolderName     string               `json:"folder_name"`
	FolderPath     string               `json:"folder_path"`
	Mode           string               `json:"mode"`
	Model          string               `json:"model,omitempty"`
	ConversationID string               `json:"conversation_id,omitempty"`
	Reply          string               `json:"reply,omitempty"`
	Reason         string               `json:"reason,omitempty"`
	ErrorCode      string               `json:"error_code,omitempty"`
	Changes        []backup.ChangeEntry `json:"changes,omitempty"`
	Denied         []backup.DeniedEntry `json:"denied,omitempty"`
	CreatedAt      int64                `json:"created_at"`
	UpdatedAt      int64                `json:"updated_at"`
}

// RunRequest 传给 Runner 的单次任务执行上下文。
type RunRequest struct {
	TaskID   string
	Prompt   string
	Model    string
	Mode     string
	Folder   config.FolderAuth
	Gate     *gate.Gate
	OnConvID func(convID string)
}

// RunResult 是 Runner 返回的结果摘要。
type RunResult struct {
	ConversationID string
	Reply          string
	ErrorCode      string
}

// Runner 抽象云端对话与工具流执行（生产接 remote.Client，测试接 mockcloud）。
type Runner interface {
	RunTask(ctx context.Context, req RunRequest) (RunResult, error)
}

// Engine 管理任务队列、持久化、恢复、取消与同目录写锁。
type Engine struct {
	stateDir string
	cfg      *config.Config
	gate     *gate.Gate
	runner   Runner
	timeout  time.Duration

	mu          sync.Mutex
	tasks       map[string]*Record
	cancels     map[string]context.CancelFunc
	doneChans   map[string]chan struct{}
	writeLocked map[string]string // lower(folderPath) -> taskID
}

// NewEngine 加载历史任务记录；凡上次为 queued/running 的任务一律标记 failed/interrupted（不自动重跑）。
func NewEngine(stateDir string, cfg *config.Config, g *gate.Gate, runner Runner) (*Engine, error) {
	if err := os.MkdirAll(filepath.Join(stateDir, "tasks"), 0o700); err != nil {
		return nil, err
	}
	e := &Engine{
		stateDir:    stateDir,
		cfg:         cfg,
		gate:        g,
		runner:      runner,
		timeout:     10 * time.Minute,
		tasks:       make(map[string]*Record),
		cancels:     make(map[string]context.CancelFunc),
		doneChans:   make(map[string]chan struct{}),
		writeLocked: make(map[string]string),
	}
	if err := e.loadExisting(); err != nil {
		return nil, err
	}
	return e, nil
}

// SetTimeout 调整单任务默认超时时间。
func (e *Engine) SetTimeout(d time.Duration) {
	if d > 0 {
		e.mu.Lock()
		e.timeout = d
		e.mu.Unlock()
	}
}

// TaskDir 返回指定任务的本地目录路径。
func (e *Engine) TaskDir(taskID string) string {
	return filepath.Join(e.stateDir, "tasks", taskID)
}

func (e *Engine) loadExisting() error {
	base := filepath.Join(e.stateDir, "tasks")
	entries, err := os.ReadDir(base)
	if err != nil {
		return err
	}
	for _, ent := range entries {
		if !ent.IsDir() {
			continue
		}
		p := filepath.Join(base, ent.Name(), "task.json")
		raw, rerr := os.ReadFile(p)
		if rerr != nil {
			continue
		}
		var rec Record
		if json.Unmarshal(raw, &rec) != nil || rec.ID == "" {
			continue
		}
		if rec.Status == StatusQueued || rec.Status == StatusRunning {
			rec.Status = StatusFailed
			rec.Reason = "interrupted"
			rec.UpdatedAt = time.Now().Unix()
			_ = e.saveRecordLocked(&rec)
		}
		e.tasks[rec.ID] = &rec
	}
	return nil
}

func (e *Engine) saveRecordLocked(rec *Record) error {
	dir := e.TaskDir(rec.ID)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	data, err := json.MarshalIndent(rec, "", "  ")
	if err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, ".task-*.tmp")
	if err != nil {
		return err
	}
	tmp := f.Name()
	if _, err := f.Write(data); err != nil {
		_ = f.Close()
		_ = os.Remove(tmp)
		return err
	}
	if err := f.Sync(); err != nil {
		_ = f.Close()
		_ = os.Remove(tmp)
		return err
	}
	if err := f.Close(); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	dst := filepath.Join(dir, "task.json")
	if err := replaceAtomic(tmp, dst); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return nil
}

// Start 立即校验授权与写锁并返回 task_id（FR-30，不阻塞等待任务结束）。
func (e *Engine) Start(prompt, folderTarget, reqMode, model string) (*Record, error) {
	if strings.TrimSpace(prompt) == "" {
		return nil, errors.New("prompt 不能为空")
	}
	if e.runner == nil {
		return nil, errors.New("channel_unavailable: 未配置任务执行通道")
	}
	folder, ok := e.cfg.ResolveFolder(folderTarget)
	if !ok {
		return nil, errors.New("folder_not_allowed: 文件夹未授权，请先运行 mgd folder add")
	}
	mode := strings.TrimSpace(reqMode)
	if mode == "" {
		mode = folder.Mode
	}
	if mode != config.ModeReadOnly && mode != config.ModeReadWrite {
		return nil, fmt.Errorf("无效任务模式 %q", mode)
	}
	if mode == config.ModeReadWrite && folder.Mode != config.ModeReadWrite {
		return nil, errors.New("folder_read_only: 请求读写模式超过文件夹授权")
	}

	e.mu.Lock()
	defer e.mu.Unlock()
	lockKey := strings.ToLower(filepath.Clean(folder.Path))
	if mode == config.ModeReadWrite {
		if holder, busy := e.writeLocked[lockKey]; busy {
			return nil, fmt.Errorf("folder_busy: 同一文件夹已有可写任务运行中 (%s)", holder)
		}
	}

	id := newTaskID()
	now := time.Now().Unix()
	rec := &Record{
		ID:         id,
		Status:     StatusQueued,
		Prompt:     prompt,
		FolderName: folder.Name,
		FolderPath: folder.Path,
		Mode:       mode,
		Model:      model,
		CreatedAt:  now,
		UpdatedAt:  now,
	}
	if err := e.saveRecordLocked(rec); err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), e.timeout)
	done := make(chan struct{})
	e.tasks[id] = rec
	e.cancels[id] = cancel
	e.doneChans[id] = done
	if mode == config.ModeReadWrite {
		e.writeLocked[lockKey] = id
	}
	cp := *rec
	go e.runTask(ctx, rec, folder, lockKey, done)
	return &cp, nil
}

func (e *Engine) runTask(ctx context.Context, rec *Record, folder config.FolderAuth, lockKey string, done chan struct{}) {
	defer func() {
		e.gate.Revoke(rec.ID)
		e.mu.Lock()
		if rec.Mode == config.ModeReadWrite && e.writeLocked[lockKey] == rec.ID {
			delete(e.writeLocked, lockKey)
		}
		delete(e.cancels, rec.ID)
		close(done)
		e.mu.Unlock()
	}()

	exec, err := fsx.NewExecutor(folder.Path, e.cfg.MaxFileSZ)
	if err != nil {
		e.finish(rec, StatusFailed, err.Error(), "folder_not_allowed", "")
		return
	}
	defer exec.Close()

	bak, err := backup.NewManager(e.TaskDir(rec.ID))
	if err != nil {
		e.finish(rec, StatusFailed, err.Error(), "backup_failed", "")
		return
	}

	e.mu.Lock()
	if ctx.Err() != nil {
		e.mu.Unlock()
		e.finish(rec, StatusCancelled, "cancelled", "", "")
		return
	}
	rec.Status = StatusRunning
	rec.UpdatedAt = time.Now().Unix()
	_ = e.saveRecordLocked(rec)
	e.mu.Unlock()

	binding := &gate.TaskBinding{
		TaskID: rec.ID,
		Mode:   rec.Mode,
		Exec:   exec,
		Backup: bak,
	}
	e.gate.Register(binding)

	res, runErr := e.runner.RunTask(ctx, RunRequest{
		TaskID: rec.ID,
		Prompt: rec.Prompt,
		Model:  rec.Model,
		Mode:   rec.Mode,
		Folder: folder,
		Gate:   e.gate,
		OnConvID: func(convID string) {
			e.gate.BindConversation(rec.ID, convID)
			e.mu.Lock()
			rec.ConversationID = convID
			rec.UpdatedAt = time.Now().Unix()
			_ = e.saveRecordLocked(rec)
			e.mu.Unlock()
		},
	})
	if res.ConversationID != "" {
		e.mu.Lock()
		rec.ConversationID = res.ConversationID
		e.mu.Unlock()
	}

	switch {
	case errors.Is(ctx.Err(), context.Canceled):
		e.finish(rec, StatusCancelled, "cancelled", "", res.Reply)
	case errors.Is(ctx.Err(), context.DeadlineExceeded):
		e.finish(rec, StatusTimedOut, "timeout", "timeout", res.Reply)
	case runErr != nil:
		e.finish(rec, StatusFailed, runErr.Error(), res.ErrorCode, res.Reply)
	default:
		e.finish(rec, StatusSucceeded, "", "", res.Reply)
	}
}

func (e *Engine) finish(rec *Record, status Status, reason, errCode, reply string) {
	changes, denied, _ := backup.BuildManifest(e.TaskDir(rec.ID))
	e.mu.Lock()
	defer e.mu.Unlock()
	if rec.Status.Terminal() {
		return
	}
	rec.Status = status
	rec.Reason = reason
	rec.ErrorCode = errCode
	rec.Reply = reply
	rec.Changes = changes
	rec.Denied = denied
	rec.UpdatedAt = time.Now().Unix()
	_ = e.saveRecordLocked(rec)
}

// Wait 最多等待 waitSeconds（默认 30，上限 45，FR-31），到点返回当前进度。
func (e *Engine) Wait(taskID string, waitSeconds int) (*Record, error) {
	if waitSeconds <= 0 {
		waitSeconds = 30
	}
	if waitSeconds > 45 {
		waitSeconds = 45
	}
	e.mu.Lock()
	rec, ok := e.tasks[taskID]
	done := e.doneChans[taskID]
	if !ok {
		e.mu.Unlock()
		return nil, fmt.Errorf("未找到任务: %s", taskID)
	}
	if rec.Status.Terminal() || done == nil {
		cp := *rec
		e.mu.Unlock()
		return &cp, nil
	}
	e.mu.Unlock()

	timer := time.NewTimer(time.Duration(waitSeconds) * time.Second)
	defer timer.Stop()
	select {
	case <-done:
	case <-timer.C:
	}
	return e.Get(taskID)
}

// Cancel 取消任务并立即撤销 gate 绑定，确保不再产生任何新写入（FR-32）。
func (e *Engine) Cancel(taskID string) (*Record, error) {
	e.gate.Revoke(taskID)
	e.mu.Lock()
	_, ok := e.tasks[taskID]
	cancel := e.cancels[taskID]
	done := e.doneChans[taskID]
	if !ok {
		e.mu.Unlock()
		return nil, fmt.Errorf("未找到任务: %s", taskID)
	}
	if cancel != nil {
		cancel()
	}
	e.mu.Unlock()

	if done != nil {
		timer := time.NewTimer(3 * time.Second)
		defer timer.Stop()
		select {
		case <-done:
		case <-timer.C:
		}
	}
	return e.Get(taskID)
}

// Get 返回任务快照（含最新改动清单）。
func (e *Engine) Get(taskID string) (*Record, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	rec, ok := e.tasks[taskID]
	if !ok {
		return nil, fmt.Errorf("未找到任务: %s", taskID)
	}
	cp := *rec
	return &cp, nil
}

// List 按创建时间倒序返回全部任务记录。
func (e *Engine) List() []Record {
	e.mu.Lock()
	defer e.mu.Unlock()
	out := make([]Record, 0, len(e.tasks))
	for _, r := range e.tasks {
		out = append(out, *r)
	}
	sort.Slice(out, func(i, j int) bool {
		return out[i].CreatedAt > out[j].CreatedAt
	})
	return out
}

// ActiveTaskID 返回当前仍在运行中的任务 ID（若有）。
func (e *Engine) ActiveTaskID() string {
	e.mu.Lock()
	defer e.mu.Unlock()
	for id, r := range e.tasks {
		if r.Status == StatusRunning || r.Status == StatusQueued {
			return id
		}
	}
	return ""
}

func newTaskID() string {
	var b [6]byte
	_, _ = rand.Read(b[:])
	return fmt.Sprintf("t_%s_%s", time.Now().Format("20060102_150405"), hex.EncodeToString(b[:]))
}
