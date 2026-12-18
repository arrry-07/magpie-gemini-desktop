package backup

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// AuditEntry 对应 audit.jsonl 的单行记录（绝不包含文件内容或令牌）。
type AuditEntry struct {
	TimestampUnix int64  `json:"timestamp_unix"`
	Tool          string `json:"tool"`
	Path          string `json:"path"`
	Action        string `json:"action"` // read / list / find / search / created / modified / denied
	SHA256Before  string `json:"sha256_before,omitempty"`
	SHA256After   string `json:"sha256_after,omitempty"`
	Backup        bool   `json:"backup,omitempty"`
	BackupKey     string `json:"backup_key,omitempty"`
	Allowed       bool   `json:"allowed"`
	ErrorCode     string `json:"error_code,omitempty"`
	Error         string `json:"error,omitempty"`
}

// ChangeEntry 对应架构第 7.1 节的准确改动清单条目（以本机执行记录为准）。
type ChangeEntry struct {
	Path         string `json:"path"`
	Action       string `json:"action"` // created / modified
	SHA256Before string `json:"sha256_before,omitempty"`
	SHA256After  string `json:"sha256_after,omitempty"`
	Backup       bool   `json:"backup"`
}

// DeniedEntry 记录被 gate 拒绝的调用摘要。
type DeniedEntry struct {
	Tool      string `json:"tool"`
	Path      string `json:"path"`
	ErrorCode string `json:"error_code"`
	Error     string `json:"error"`
}

// RestoreResult 记录按任务恢复的结果。
type RestoreResult struct {
	Restored []string `json:"restored"`
	Skipped  []string `json:"skipped"`
	Errors   []string `json:"errors,omitempty"`
}

// SHA256Hex 返回字节切片的 SHA-256 小写十六进制摘要。
func SHA256Hex(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

// Manager 管理单个任务目录下的备份副本与审计日志。
type Manager struct {
	mu        sync.Mutex
	taskDir   string
	backupDir string
	auditPath string
}

// NewManager 初始化任务备份与审计目录。
func NewManager(taskDir string) (*Manager, error) {
	backupDir := filepath.Join(taskDir, "backup")
	if err := os.MkdirAll(backupDir, 0o700); err != nil {
		return nil, err
	}
	return &Manager{
		taskDir:   taskDir,
		backupDir: backupDir,
		auditPath: filepath.Join(taskDir, "audit.jsonl"),
	}, nil
}

// TaskDir 返回任务数据目录。
func (m *Manager) TaskDir() string { return m.taskDir }

func backupKeyFor(relPath string) string {
	sum := sha256.Sum256([]byte(strings.ToLower(relPath)))
	return hex.EncodeToString(sum[:16]) + ".bak"
}

// SaveBackup 将原文件内容写入 backup\；若同一文件在本任务内首次备份则返回其 key 和 SHA-256。
// 若备份失败，调用方必须中止写入（FR-22）。
func (m *Manager) SaveBackup(relPath string, orig []byte) (key string, sha string, err error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := os.MkdirAll(m.backupDir, 0o700); err != nil {
		return "", "", err
	}
	sha = SHA256Hex(orig)
	key = backupKeyFor(relPath)
	dst := filepath.Join(m.backupDir, key)
	// 若同一文件已被本任务备份过，保留任务开始前的原始副本（确保可完整恢复）。
	if _, statErr := os.Stat(dst); statErr == nil {
		return key, sha, nil
	}
	f, err := os.CreateTemp(m.backupDir, ".bak-*.tmp")
	if err != nil {
		return "", "", err
	}
	tmp := f.Name()
	cleanup := func() {
		_ = f.Close()
		_ = os.Remove(tmp)
	}
	if _, err := f.Write(orig); err != nil {
		cleanup()
		return "", "", err
	}
	if err := f.Sync(); err != nil {
		cleanup()
		return "", "", err
	}
	if err := f.Close(); err != nil {
		_ = os.Remove(tmp)
		return "", "", err
	}
	if err := os.Rename(tmp, dst); err != nil {
		_ = os.Remove(tmp)
		return "", "", err
	}
	return key, sha, nil
}

// AppendAudit 追加一条脱敏审计记录（不写文件内容）。
func (m *Manager) AppendAudit(e AuditEntry) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if e.TimestampUnix == 0 {
		e.TimestampUnix = time.Now().Unix()
	}
	line, err := json.Marshal(e)
	if err != nil {
		return err
	}
	line = append(line, '\n')
	f, err := os.OpenFile(m.auditPath, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	defer f.Close()
	_, err = f.Write(line)
	return err
}

// ReadAudit 读取任务目录的全部审计条目。
func ReadAudit(taskDir string) ([]AuditEntry, error) {
	data, err := os.ReadFile(filepath.Join(taskDir, "audit.jsonl"))
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	lines := strings.Split(string(data), "\n")
	out := make([]AuditEntry, 0, len(lines))
	for _, ln := range lines {
		ln = strings.TrimSpace(ln)
		if ln == "" {
			continue
		}
		var e AuditEntry
		if err := json.Unmarshal([]byte(ln), &e); err == nil {
			out = append(out, e)
		}
	}
	return out, nil
}

// BuildManifest 从 audit.jsonl 汇总准确的改动清单与被拒绝调用。
func BuildManifest(taskDir string) ([]ChangeEntry, []DeniedEntry, error) {
	entries, err := ReadAudit(taskDir)
	if err != nil {
		return nil, nil, err
	}
	byPath := make(map[string]*ChangeEntry)
	var order []string
	var denied []DeniedEntry
	for _, e := range entries {
		if !e.Allowed {
			denied = append(denied, DeniedEntry{
				Tool:      e.Tool,
				Path:      e.Path,
				ErrorCode: e.ErrorCode,
				Error:     e.Error,
			})
			continue
		}
		if e.Action != "created" && e.Action != "modified" {
			continue
		}
		cur, exists := byPath[e.Path]
		if !exists {
			c := &ChangeEntry{
				Path:         e.Path,
				Action:       e.Action,
				SHA256Before: e.SHA256Before,
				SHA256After:  e.SHA256After,
				Backup:       e.Backup,
			}
			byPath[e.Path] = c
			order = append(order, e.Path)
			continue
		}
		cur.SHA256After = e.SHA256After
		cur.Backup = cur.Backup || e.Backup
	}
	changes := make([]ChangeEntry, 0, len(order))
	for _, p := range order {
		changes = append(changes, *byPath[p])
	}
	return changes, denied, nil
}

// Restore 按任务审计与备份恢复修改过的文件（M3-3）。
// 恢复前比对磁盘当前 SHA-256 是否仍等于任务记录的 SHA256After；若已被别人改动则拒绝覆盖并记录在 Errors 中。
func Restore(taskDir, folderRoot string) (*RestoreResult, error) {
	entries, err := ReadAudit(taskDir)
	if err != nil {
		return nil, err
	}
	type restoreRec struct {
		path      string
		backupKey string
		afterSHA  string
		beforeSHA string
	}
	records := make(map[string]*restoreRec)
	var order []string
	for _, e := range entries {
		if !e.Allowed || e.Action != "modified" || !e.Backup || e.BackupKey == "" {
			continue
		}
		rec, ok := records[e.Path]
		if !ok {
			rec = &restoreRec{
				path:      e.Path,
				backupKey: e.BackupKey,
				beforeSHA: e.SHA256Before,
				afterSHA:  e.SHA256After,
			}
			records[e.Path] = rec
			order = append(order, e.Path)
			continue
		}
		rec.afterSHA = e.SHA256After
	}

	absRoot, err := filepath.Abs(folderRoot)
	if err != nil {
		return nil, err
	}
	if canonical, err := filepath.EvalSymlinks(absRoot); err == nil {
		absRoot = canonical
	}
	root, err := os.OpenRoot(absRoot)
	if err != nil {
		return nil, fmt.Errorf("打开恢复目标目录失败: %w", err)
	}
	defer root.Close()

	res := &RestoreResult{Restored: []string{}, Skipped: []string{}}
	for _, p := range order {
		rec := records[p]
		f, err := root.Open(p)
		if err != nil {
			res.Errors = append(res.Errors, fmt.Sprintf("%s: 打开当前文件失败: %v", p, err))
			continue
		}
		if verr := verifyRestoreHandle(f, absRoot); verr != nil {
			_ = f.Close()
			res.Errors = append(res.Errors, fmt.Sprintf("%s: %v", p, verr))
			continue
		}
		cur, err := io.ReadAll(f)
		_ = f.Close()
		if err != nil {
			res.Errors = append(res.Errors, fmt.Sprintf("%s: 读取当前文件失败: %v", p, err))
			continue
		}
		curSHA := SHA256Hex(cur)
		if curSHA == rec.beforeSHA {
			res.Skipped = append(res.Skipped, p)
			continue
		}
		if curSHA != rec.afterSHA {
			res.Errors = append(res.Errors, fmt.Sprintf("%s: 文件在任务完成后又被修改，拒绝盲目覆盖", p))
			continue
		}
		bakData, err := os.ReadFile(filepath.Join(taskDir, "backup", rec.backupKey))
		if err != nil {
			res.Errors = append(res.Errors, fmt.Sprintf("%s: 读取备份失败: %v", p, err))
			continue
		}
		if SHA256Hex(bakData) != rec.beforeSHA {
			res.Errors = append(res.Errors, fmt.Sprintf("%s: 备份指纹不匹配，拒绝恢复", p))
			continue
		}
		absDst := filepath.Join(absRoot, filepath.FromSlash(p))
		tmpF, err := os.CreateTemp(filepath.Dir(absDst), ".mgd-restore-*.tmp")
		if err != nil {
			res.Errors = append(res.Errors, fmt.Sprintf("%s: 创建恢复临时文件失败: %v", p, err))
			continue
		}
		tmpName := tmpF.Name()
		if _, err := tmpF.Write(bakData); err != nil {
			_ = tmpF.Close()
			_ = os.Remove(tmpName)
			res.Errors = append(res.Errors, fmt.Sprintf("%s: 写入恢复临时文件失败: %v", p, err))
			continue
		}
		if err := tmpF.Sync(); err != nil {
			_ = tmpF.Close()
			_ = os.Remove(tmpName)
			res.Errors = append(res.Errors, fmt.Sprintf("%s: 刷盘恢复临时文件失败: %v", p, err))
			continue
		}
		if err := tmpF.Close(); err != nil {
			_ = os.Remove(tmpName)
			res.Errors = append(res.Errors, fmt.Sprintf("%s: 关闭恢复临时文件失败: %v", p, err))
			continue
		}
		if err := replaceAtomic(tmpName, absDst); err != nil {
			_ = os.Remove(tmpName)
			res.Errors = append(res.Errors, fmt.Sprintf("%s: 原子恢复失败: %v", p, err))
			continue
		}
		res.Restored = append(res.Restored, p)
	}
	return res, nil
}
