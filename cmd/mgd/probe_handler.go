package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"strings"

	"github.com/arrry-07/magpie-gemini-desktop/internal/proto"
	"github.com/arrry-07/magpie-gemini-desktop/internal/remote"
)

// probeHandler 是仅用于 M0-5 验证的最小沙箱执行器（非 M1 完整 fsx）。
// 仅支持单一授权空文件夹内的 list_dir / read_file / write_file，依托 os.Root 并补充 Windows 路径校验。
type probeHandler struct {
	root    *os.Root
	rootDir string
	maxSize int64
}

func newProbeHandler(dir string) (*probeHandler, error) {
	abs, err := filepath.Abs(dir)
	if err != nil {
		return nil, err
	}
	if canonical, err := filepath.EvalSymlinks(abs); err == nil {
		abs = canonical
	}
	r, err := os.OpenRoot(abs)
	if err != nil {
		return nil, fmt.Errorf("打开 M0 测试目录失败: %w", err)
	}
	return &probeHandler{
		root:    r,
		rootDir: abs,
		maxSize: 1024 * 1024, // 1 MiB
	}, nil
}

func (h *probeHandler) Close() error {
	if h.root != nil {
		return h.root.Close()
	}
	return nil
}

func (h *probeHandler) Declarations() []proto.FunctionDecl {
	return []proto.FunctionDecl{
		{
			Name:        "list_dir",
			Description: "List files in the authorized test folder.",
			Parameters: &proto.SchemaDef{
				Type: proto.TypeObject,
				Properties: map[string]*proto.SchemaDef{
					"path": {Type: proto.TypeString, Description: "Relative path inside the test folder"},
				},
			},
		},
		{
			Name:        "read_file",
			Description: "Read a UTF-8 file inside the authorized test folder.",
			Parameters: &proto.SchemaDef{
				Type: proto.TypeObject,
				Properties: map[string]*proto.SchemaDef{
					"path": {Type: proto.TypeString, Description: "Relative file path"},
				},
				Required: []string{"path"},
			},
		},
		{
			Name:        "write_file",
			Description: "Write a UTF-8 file inside the authorized test folder.",
			Parameters: &proto.SchemaDef{
				Type: proto.TypeObject,
				Properties: map[string]*proto.SchemaDef{
					"path":    {Type: proto.TypeString, Description: "Relative file path"},
					"content": {Type: proto.TypeString, Description: "File content"},
				},
				Required: []string{"path", "content"},
			},
		},
	}
}

var windowsReserved = map[string]bool{
	"CON": true, "PRN": true, "AUX": true, "NUL": true,
	"COM1": true, "COM2": true, "COM3": true, "COM4": true, "COM5": true, "COM6": true, "COM7": true, "COM8": true, "COM9": true,
	"LPT1": true, "LPT2": true, "LPT3": true, "LPT4": true, "LPT5": true, "LPT6": true, "LPT7": true, "LPT8": true, "LPT9": true,
}

func validateRelPath(raw string) (string, error) {
	if raw == "" || raw == "." {
		return ".", nil
	}
	s := raw
	if strings.ContainsRune(s, '\x00') || strings.Contains(s, ":") {
		return "", errors.New("路径含非法字符或盘符/ADS")
	}
	if strings.HasPrefix(s, "/") || strings.HasPrefix(s, "\\") {
		return "", errors.New("禁止绝对路径或 UNC 路径")
	}
	norm := strings.ReplaceAll(s, "\\", "/")
	parts := strings.Split(norm, "/")
	for _, seg := range parts {
		if seg == "" || seg == "." {
			continue
		}
		if seg == ".." {
			return "", errors.New("禁止路径穿越 (..)")
		}
		if strings.HasSuffix(seg, ".") || strings.HasSuffix(seg, " ") {
			return "", errors.New("禁止末尾点或空格")
		}
		base := strings.ToUpper(seg)
		if dot := strings.IndexByte(base, '.'); dot >= 0 {
			base = base[:dot]
		}
		if windowsReserved[base] {
			return "", errors.New("禁止 Windows 设备保留名")
		}
	}
	cleaned := path.Clean(norm)
	if cleaned == ".." || strings.HasPrefix(cleaned, "../") || strings.HasPrefix(cleaned, "/") {
		return "", errors.New("路径越界")
	}
	return cleaned, nil
}

func (h *probeHandler) Handle(_ context.Context, call remote.ToolCall) remote.ToolResult {
	res := remote.ToolResult{ID: call.ID, Name: call.Name}
	rawPath, _ := call.Args["path"].(string)
	rel, err := validateRelPath(rawPath)
	if err != nil {
		res.Error = "path_rejected: " + err.Error()
		return res
	}
	switch strings.TrimPrefix(call.Name, "client:") {
	case "list_dir":
		f, err := h.root.Open(rel)
		if err != nil {
			res.Error = "open_dir_failed"
			return res
		}
		defer f.Close()
		entries, err := f.ReadDir(-1)
		if err != nil {
			res.Error = "read_dir_failed"
			return res
		}
		names := make([]string, 0, len(entries))
		for _, e := range entries {
			names = append(names, e.Name())
		}
		res.Response = map[string]any{"entries": names}
		return res

	case "read_file":
		if rel == "." {
			res.Error = "path_rejected: 必须指定文件"
			return res
		}
		f, err := h.root.Open(rel)
		if err != nil {
			res.Error = "open_file_failed"
			return res
		}
		defer f.Close()
		if err := checkOpenedFileSafe(f, h.rootDir, true); err != nil {
			res.Error = "path_rejected: " + err.Error()
			return res
		}
		data, err := io.ReadAll(io.LimitReader(f, h.maxSize+1))
		if err != nil {
			res.Error = "read_file_failed"
			return res
		}
		if int64(len(data)) > h.maxSize {
			res.Error = "file_too_large"
			return res
		}
		res.Response = map[string]any{"content": string(data)}
		return res

	case "write_file":
		if rel == "." {
			res.Error = "path_rejected: 必须指定文件"
			return res
		}
		content, ok := call.Args["content"].(string)
		if !ok {
			res.Error = "invalid_content"
			return res
		}
		if int64(len(content)) > h.maxSize {
			res.Error = "file_too_large"
			return res
		}
		if dir := path.Dir(rel); dir != "." {
			res.Error = "mkdir_unsupported_in_m0_probe"
			return res
		}
		if base := strings.ToLower(strings.TrimRight(path.Base(rel), ". ")); base == ".env" || strings.HasPrefix(base, ".env.") || base == "token.dat" || base == "google_accounts.json" || base == "oauth_creds.json" {
			res.Error = "path_rejected: 拒绝写入敏感文件"
			return res
		}
		// 硬性规则 #5：M0 探针不实现备份，因此仅允许新建文件（O_EXCL），禁止覆盖已有文件。
		f, err := h.root.OpenFile(rel, os.O_CREATE|os.O_WRONLY|os.O_EXCL, 0o600)
		if errors.Is(err, os.ErrExist) {
			res.Error = "overwrite_refused_in_m0_no_backup"
			return res
		}
		if err != nil {
			res.Error = "write_open_failed"
			return res
		}
		if err := checkOpenedFileSafe(f, h.rootDir, false); err != nil {
			_ = f.Close()
			_ = h.root.Remove(rel)
			res.Error = "path_rejected: " + err.Error()
			return res
		}
		if _, err := io.WriteString(f, content); err != nil {
			_ = f.Close()
			res.Error = "write_failed"
			return res
		}
		if err := f.Close(); err != nil {
			res.Error = "write_close_failed"
			return res
		}
		res.Response = map[string]any{"ok": true, "bytes": len(content)}
		return res

	default:
		res.Error = "tool_not_allowed_in_m0"
		return res
	}
}
