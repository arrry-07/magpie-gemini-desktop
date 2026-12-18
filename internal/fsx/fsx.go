package fsx

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"

	"github.com/arrry-07/magpie-gemini-desktop/internal/backup"
)

// ErrorCode 用于把 fsx 错误映射到架构第 7.2 节错误码。
type Error struct {
	Code string
	Msg  string
}

func (e *Error) Error() string { return e.Msg }

func fsErr(code, msg string) error { return &Error{Code: code, Msg: msg} }

// ReadResult 表示一次只读文件读取的结果。
type ReadResult struct {
	Path    string
	Content string
	SHA256  string
	Info    EncodingInfo
	Size    int64
}

// WriteResult 表示一次写入或片段替换的磁盘真实结果。
type WriteResult struct {
	Path         string
	Action       string // "created" 或 "modified"
	SHA256Before string
	SHA256After  string
	Backup       bool
	BackupKey    string
}

// SearchHit 表示一次按内容搜索的命中条目。
type SearchHit struct {
	Path string `json:"path"`
	Line int    `json:"line"`
	Text string `json:"text"`
}

// BackupFunc 在覆盖已有文件前必须成功执行（FR-22）。
type BackupFunc func(relPath string, orig []byte) (key string, sha string, err error)

// Executor 在单个已授权文件夹内执行安全的文件操作（依托 os.Root + 架构 §6.1 三条补强）。
type Executor struct {
	root    *os.Root
	rootDir string
	maxSize int64
}

// NewExecutor 打开并锚定授权文件夹。
func NewExecutor(dir string, maxSize int64) (*Executor, error) {
	if maxSize <= 0 {
		maxSize = 2 * 1024 * 1024
	}
	abs, err := filepath.Abs(dir)
	if err != nil {
		return nil, err
	}
	if canonical, err := filepath.EvalSymlinks(abs); err == nil {
		abs = canonical
	}
	root, err := os.OpenRoot(abs)
	if err != nil {
		return nil, fmt.Errorf("打开授权目录失败: %w", err)
	}
	return &Executor{root: root, rootDir: abs, maxSize: maxSize}, nil
}

// Close 关闭底层 os.Root 句柄。
func (e *Executor) Close() error {
	if e.root != nil {
		return e.root.Close()
	}
	return nil
}

// RootDir 返回规整后的授权目录绝对路径。
func (e *Executor) RootDir() string { return e.rootDir }

var windowsReserved = map[string]bool{
	"CON": true, "PRN": true, "AUX": true, "NUL": true,
	"COM1": true, "COM2": true, "COM3": true, "COM4": true, "COM5": true, "COM6": true, "COM7": true, "COM8": true, "COM9": true,
	"LPT1": true, "LPT2": true, "LPT3": true, "LPT4": true, "LPT5": true, "LPT6": true, "LPT7": true, "LPT8": true, "LPT9": true,
}

// ValidateRelPath 校验相对路径语法（拦截穿越、盘符、ADS、保留名、末尾点/空格）。
func ValidateRelPath(raw string) (string, error) {
	if raw == "" || raw == "." {
		return ".", nil
	}
	if strings.ContainsRune(raw, '\x00') || strings.Contains(raw, ":") {
		return "", fsErr("path_rejected", "路径包含非法字符、盘符或 ADS")
	}
	if strings.HasPrefix(raw, "/") || strings.HasPrefix(raw, `\`) {
		return "", fsErr("path_rejected", "禁止绝对路径或 UNC 路径")
	}
	norm := strings.ReplaceAll(raw, `\`, "/")
	for _, seg := range strings.Split(norm, "/") {
		if seg == "" || seg == "." {
			continue
		}
		if seg == ".." {
			return "", fsErr("path_rejected", "禁止路径穿越 (..)")
		}
		if strings.HasSuffix(seg, ".") || strings.HasSuffix(seg, " ") {
			return "", fsErr("path_rejected", "禁止末尾点或空格")
		}
		base := strings.ToUpper(seg)
		if dot := strings.IndexByte(base, '.'); dot >= 0 {
			base = base[:dot]
		}
		if windowsReserved[base] {
			return "", fsErr("path_rejected", "禁止 Windows 设备保留名")
		}
	}
	cleaned := path.Clean(norm)
	if cleaned == ".." || strings.HasPrefix(cleaned, "../") || strings.HasPrefix(cleaned, "/") {
		return "", fsErr("path_rejected", "路径越出授权目录")
	}
	return cleaned, nil
}

// IsSensitiveName 对规整后的真实文件名（忽略大小写与尾点/空格）判断是否属敏感文件（FR-13）。
func IsSensitiveName(rel string) bool {
	base := strings.ToLower(strings.TrimRight(path.Base(filepath.ToSlash(rel)), ". "))
	switch base {
	case ".env", "token.dat", "oauth_creds.json", "google_accounts.json", "id_rsa", "id_ed25519", "id_ecdsa", "id_dsa":
		return true
	}
	if strings.HasPrefix(base, ".env.") && base != ".env.example" {
		return true
	}
	if strings.HasSuffix(base, ".pem") || strings.HasSuffix(base, ".key") || strings.HasSuffix(base, ".pfx") || strings.HasSuffix(base, ".p12") {
		return true
	}
	if strings.HasPrefix(base, "credentials") && strings.HasSuffix(base, ".json") {
		return true
	}
	if strings.HasPrefix(base, "client_secret") && strings.HasSuffix(base, ".json") {
		return true
	}
	return false
}

// IsProtectedWritePath 判断写入是否落入可执行/配置敏感目录（架构 §6.2）。
func IsProtectedWritePath(rel string) bool {
	norm := strings.ToLower(strings.Trim(strings.ReplaceAll(rel, `\`, "/"), "/"))
	segs := strings.Split(norm, "/")
	if len(segs) == 0 || segs[0] == "" {
		return false
	}
	switch segs[0] {
	case ".git", ".vscode", ".claude", ".codex", ".orca":
		return true
	}
	if len(segs) >= 2 && segs[0] == ".github" && segs[1] == "workflows" {
		return true
	}
	return false
}

// ListDir 列出目录内容，隐去或标记敏感项。
func (e *Executor) ListDir(raw string) ([]string, error) {
	rel, err := ValidateRelPath(raw)
	if err != nil {
		return nil, err
	}
	f, err := e.root.Open(rel)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	if _, err := inspectHandle(f, e.rootDir, false); err != nil {
		return nil, fsErr("path_rejected", err.Error())
	}
	entries, err := f.ReadDir(-1)
	if err != nil {
		return nil, err
	}
	out := make([]string, 0, len(entries))
	for _, ent := range entries {
		name := ent.Name()
		if ent.IsDir() {
			out = append(out, name+"/")
		} else {
			out = append(out, name)
		}
	}
	return out, nil
}

// ReadFile 读取 UTF-8/UTF-16 文本文件并返回内容与 SHA-256 指纹。
func (e *Executor) ReadFile(raw string) (*ReadResult, error) {
	rel, err := ValidateRelPath(raw)
	if err != nil {
		return nil, err
	}
	if rel == "." {
		return nil, fsErr("path_rejected", "必须指定具体文件路径")
	}
	if IsSensitiveName(rel) {
		return nil, fsErr("path_rejected", "拒绝读取敏感文件")
	}
	f, err := e.root.Open(rel)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	canonicalRel, err := inspectHandle(f, e.rootDir, true)
	if err != nil {
		return nil, fsErr("path_rejected", err.Error())
	}
	if IsSensitiveName(canonicalRel) {
		return nil, fsErr("path_rejected", "真实文件名命中敏感规则，拒绝读取")
	}
	fi, err := f.Stat()
	if err != nil {
		return nil, err
	}
	if fi.IsDir() {
		return nil, fsErr("path_rejected", "目标是目录，不能按文件读取")
	}
	if fi.Size() > e.maxSize {
		return nil, fsErr("file_too_large", fmt.Sprintf("文件超过大小上限 (%d 字节)", e.maxSize))
	}
	data, err := io.ReadAll(io.LimitReader(f, e.maxSize+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > e.maxSize {
		return nil, fsErr("file_too_large", fmt.Sprintf("文件超过大小上限 (%d 字节)", e.maxSize))
	}
	text, enc, err := DecodeText(data)
	if err != nil {
		return nil, fsErr("unsupported_encoding", err.Error())
	}
	return &ReadResult{
		Path:    canonicalRel,
		Content: text,
		SHA256:  backup.SHA256Hex(data),
		Info:    enc,
		Size:    int64(len(data)),
	}, nil
}

// FindFiles 按文件名子串或通配符查找文件（忽略大小写，跳过受保护目录和敏感文件）。
func (e *Executor) FindFiles(pattern string, maxResults int) ([]string, error) {
	if maxResults <= 0 || maxResults > 200 {
		maxResults = 100
	}
	pat := strings.ToLower(strings.TrimSpace(pattern))
	var out []string
	err := fs.WalkDir(e.root.FS(), ".", func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if p == "." {
			return nil
		}
		if d.IsDir() {
			if IsProtectedWritePath(p) {
				return fs.SkipDir
			}
			return nil
		}
		if IsSensitiveName(p) {
			return nil
		}
		name := strings.ToLower(d.Name())
		matched := pat == "" || strings.Contains(name, pat)
		if !matched {
			if ok, merr := path.Match(pat, name); merr == nil && ok {
				matched = true
			}
		}
		if matched {
			out = append(out, p)
			if len(out) >= maxResults {
				return fs.SkipAll
			}
		}
		return nil
	})
	if err != nil && !errors.Is(err, fs.SkipAll) {
		return nil, err
	}
	return out, nil
}

// SearchText 在可读文本文件内按字面量忽略大小写搜索（跳过二进制与敏感文件）。
func (e *Executor) SearchText(query string, maxHits int) ([]SearchHit, error) {
	q := strings.ToLower(query)
	if q == "" {
		return nil, fsErr("invalid_query", "搜索关键词不能为空")
	}
	if maxHits <= 0 || maxHits > 100 {
		maxHits = 50
	}
	var hits []SearchHit
	err := fs.WalkDir(e.root.FS(), ".", func(p string, d fs.DirEntry, err error) error {
		if err != nil || p == "." {
			return nil
		}
		if d.IsDir() {
			if IsProtectedWritePath(p) {
				return fs.SkipDir
			}
			return nil
		}
		if IsSensitiveName(p) {
			return nil
		}
		rr, rerr := e.ReadFile(p)
		if rerr != nil {
			return nil
		}
		lines := strings.Split(strings.ReplaceAll(rr.Content, "\r\n", "\n"), "\n")
		for i, line := range lines {
			if strings.Contains(strings.ToLower(line), q) {
				hits = append(hits, SearchHit{Path: p, Line: i + 1, Text: line})
				if len(hits) >= maxHits {
					return fs.SkipAll
				}
			}
		}
		return nil
	})
	if err != nil && !errors.Is(err, fs.SkipAll) {
		return nil, err
	}
	return hits, nil
}

// WriteFile 新建或覆盖文件：覆盖前校验 expectedSHA（FR-23）、备份成功（FR-22）、保留编码与换行（FR-24）、原子替换。
func (e *Executor) WriteFile(raw, content, expectedSHA string, backupFn BackupFunc) (*WriteResult, error) {
	rel, err := ValidateRelPath(raw)
	if err != nil {
		return nil, err
	}
	if rel == "." {
		return nil, fsErr("path_rejected", "必须指定具体文件路径")
	}
	if IsSensitiveName(rel) {
		return nil, fsErr("path_rejected", "拒绝写入敏感文件")
	}
	if IsProtectedWritePath(rel) {
		return nil, fsErr("path_rejected", "拒绝写入受保护目录")
	}
	if int64(len(content)) > e.maxSize {
		return nil, fsErr("file_too_large", fmt.Sprintf("内容超过大小上限 (%d 字节)", e.maxSize))
	}

	// 检查目标是否已存在
	existing, statErr := e.root.Open(rel)
	if errors.Is(statErr, os.ErrNotExist) {
		// 创建新文件（先确保父目录存在）
		dir := path.Dir(rel)
		if dir != "." {
			if IsProtectedWritePath(dir) {
				return nil, fsErr("path_rejected", "拒绝在受保护目录中创建子目录")
			}
			if err := e.mkdirAllSafe(dir); err != nil {
				return nil, err
			}
		}
		data := []byte(content)
		if err := e.writeAtomicNew(rel, data); err != nil {
			return nil, err
		}
		return &WriteResult{
			Path:        rel,
			Action:      "created",
			SHA256After: backup.SHA256Hex(data),
			Backup:      false,
		}, nil
	}
	if statErr != nil {
		return nil, statErr
	}
	canonicalRel, cerr := inspectHandle(existing, e.rootDir, true)
	if cerr != nil {
		_ = existing.Close()
		return nil, fsErr("path_rejected", cerr.Error())
	}
	if IsSensitiveName(canonicalRel) || IsProtectedWritePath(canonicalRel) {
		_ = existing.Close()
		return nil, fsErr("path_rejected", "真实路径命中敏感或受保护规则，拒绝写入")
	}
	origBytes, rerr := io.ReadAll(io.LimitReader(existing, e.maxSize+1))
	_ = existing.Close()
	if rerr != nil {
		return nil, rerr
	}
	if int64(len(origBytes)) > e.maxSize {
		return nil, fsErr("file_too_large", "原文件超过大小上限")
	}
	_, origInfo, decErr := DecodeText(origBytes)
	if decErr != nil {
		return nil, fsErr("unsupported_encoding", decErr.Error())
	}
	curSHA := backup.SHA256Hex(origBytes)
	if expectedSHA == "" || curSHA != expectedSHA {
		return nil, fsErr("file_conflict", "文件在读取后已被修改或尚未先读取，请重读后再写")
	}
	if backupFn == nil {
		return nil, fsErr("backup_failed", "未配置备份处理器，拒绝覆盖原文件")
	}
	bakKey, _, berr := backupFn(canonicalRel, origBytes)
	if berr != nil {
		return nil, fsErr("backup_failed", fmt.Sprintf("备份失败，未写入原文件: %v", berr))
	}
	newBytes := EncodeText(content, origInfo)
	if err := e.writeAtomicReplace(canonicalRel, newBytes); err != nil {
		return nil, err
	}
	return &WriteResult{
		Path:         canonicalRel,
		Action:       "modified",
		SHA256Before: curSHA,
		SHA256After:  backup.SHA256Hex(newBytes),
		Backup:       true,
		BackupKey:    bakKey,
	}, nil
}

// ReplaceText 对已有文件做唯一片段替换，保留 BOM 与换行符，先备份后原子替换。
func (e *Executor) ReplaceText(raw, oldText, newText, expectedSHA string, backupFn BackupFunc) (*WriteResult, error) {
	if oldText == "" {
		return nil, fsErr("invalid_target", "old_text 不能为空")
	}
	rr, err := e.ReadFile(raw)
	if err != nil {
		return nil, err
	}
	if expectedSHA == "" || rr.SHA256 != expectedSHA {
		return nil, fsErr("file_conflict", "文件在读取后已被修改或尚未先读取，请重读后再替换")
	}
	normOld := applyLineEnding(oldText, rr.Info.CRLF)
	normNew := applyLineEnding(newText, rr.Info.CRLF)
	count := strings.Count(rr.Content, normOld)
	if count == 0 {
		return nil, fsErr("target_not_found", "未找到待替换的文本片段")
	}
	if count > 1 {
		return nil, fsErr("target_ambiguous", "待替换片段出现多次，请提供更多上下文")
	}
	updated := strings.Replace(rr.Content, normOld, normNew, 1)
	return e.WriteFile(rr.Path, updated, rr.SHA256, backupFn)
}

func (e *Executor) mkdirAllSafe(relDir string) error {
	cur := ""
	for _, seg := range strings.Split(relDir, "/") {
		if seg == "" || seg == "." {
			continue
		}
		if cur == "" {
			cur = seg
		} else {
			cur = cur + "/" + seg
		}
		if err := e.root.Mkdir(cur, 0o700); err != nil && !errors.Is(err, os.ErrExist) {
			return err
		}
	}
	return nil
}

func (e *Executor) writeAtomicNew(rel string, data []byte) error {
	f, err := e.root.OpenFile(rel, os.O_CREATE|os.O_WRONLY|os.O_EXCL, 0o600)
	if err != nil {
		if errors.Is(err, os.ErrExist) {
			return fsErr("file_conflict", "目标文件已存在，请先读取后再写")
		}
		return err
	}
	if _, err := inspectHandle(f, e.rootDir, false); err != nil {
		_ = f.Close()
		_ = e.root.Remove(rel)
		return fsErr("path_rejected", err.Error())
	}
	if _, err := f.Write(data); err != nil {
		_ = f.Close()
		_ = e.root.Remove(rel)
		return err
	}
	if err := f.Sync(); err != nil {
		_ = f.Close()
		_ = e.root.Remove(rel)
		return err
	}
	return f.Close()
}

func (e *Executor) writeAtomicReplace(rel string, data []byte) error {
	absTarget := filepath.Join(e.rootDir, filepath.FromSlash(rel))
	dir := filepath.Dir(absTarget)
	f, err := os.CreateTemp(dir, ".mgd-*.tmp")
	if err != nil {
		return err
	}
	tmp := f.Name()
	cleanup := func() {
		_ = f.Close()
		_ = os.Remove(tmp)
	}
	if _, err := f.Write(data); err != nil {
		cleanup()
		return err
	}
	if err := f.Sync(); err != nil {
		cleanup()
		return err
	}
	if err := f.Close(); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	if err := replaceAtomic(tmp, absTarget); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return nil
}
