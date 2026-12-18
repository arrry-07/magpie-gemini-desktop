package doctor

import (
	"archive/zip"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strings"
)

// ConfigSummary 是诊断包允许包含的配置摘要。
type ConfigSummary struct {
	OK          bool     `json:"ok"`
	FolderCount int      `json:"folder_count,omitempty"`
	FolderModes []string `json:"folder_modes,omitempty"`
	Port        int      `json:"port,omitempty"`
	HasAPIToken bool     `json:"has_api_token"`
}

// AuthSummary 是诊断包允许包含的认证元数据。
type AuthSummary struct {
	OK          bool   `json:"ok"`
	Hint        string `json:"hint,omitempty"`
	Source      string `json:"source,omitempty"`
	ExpiresAt   string `json:"expires_at,omitempty"`
	HasRefresh  bool   `json:"has_refresh,omitempty"`
	ScopeDigest string `json:"scope_digest,omitempty"`
}

// Options 为诊断包提供已经脱敏的运行摘要。
type Options struct {
	StateDir  string
	Platform  string
	GoVersion string
	Config    ConfigSummary
	Auth      AuthSummary
	Sources   any
	Quota     string
	Channel   string
}

var (
	emailPattern        = regexp.MustCompile(`(?i)\b[A-Z0-9._%+\-]+@[A-Z0-9.\-]+\.[A-Z]{2,}\b`)
	bearerPattern       = regexp.MustCompile(`(?i)\bBearer\s+[A-Z0-9._~+/=-]{8,}\b`)
	oauthTokenPattern   = regexp.MustCompile(`(?i)\b(?:ya29\.|1//)[A-Z0-9._\-]{8,}\b`)
	googleKeyPattern    = regexp.MustCompile(`(?i)\b(?:AIza[0-9A-Za-z_\-]{20,}|GOCSPX-[0-9A-Za-z_\-]{8,})\b`)
	clientIDPattern     = regexp.MustCompile(`(?i)["']` + "client" + `[_-]?` + "id" + `["']\s*[:=]\s*["'][^"']+["']`)
	clientSecretPattern = regexp.MustCompile(`(?i)["']` + "client" + `[_-]?` + "secret" + `["']\s*[:=]\s*["'][^"']+["']`)
	userPathPattern     = regexp.MustCompile(`(?i)(?:[A-Z]:[\\/]+Users[\\/][^"'\s]+|\x2fUsers\x2f[^"'\s]+|\x2fhome\x2f[^"'\s]+)`)
)

// BuildReport 收集不包含文件内容、提示词正文或完整隐私路径的诊断摘要。
func BuildReport(options Options) (map[string]any, error) {
	tasks, err := readTaskSummaries(options.StateDir)
	if err != nil {
		return nil, err
	}
	platform := options.Platform
	if platform == "" {
		platform = runtime.GOOS
	}
	goVersion := options.GoVersion
	if goVersion == "" {
		goVersion = runtime.Version()
	}
	return map[string]any{
		"format_version": 1,
		"runtime": map[string]any{
			"platform":   platform,
			"go_version": goVersion,
		},
		"config": options.Config,
		"auth":   options.Auth,
		"folders": map[string]any{
			"count": options.Config.FolderCount,
			"modes": options.Config.FolderModes,
		},
		"tasks":   tasks,
		"sources": options.Sources,
		"quota":   options.Quota,
		"channel": options.Channel,
	}, nil
}

type rawTask struct {
	ID        string `json:"task_id"`
	Status    string `json:"status"`
	Mode      string `json:"mode"`
	Reason    string `json:"reason"`
	ErrorCode string `json:"error_code"`
	CreatedAt int64  `json:"created_at"`
	UpdatedAt int64  `json:"updated_at"`
	Changes   []any  `json:"changes"`
	Denied    []any  `json:"denied"`
}

func readTaskSummaries(stateDir string) ([]map[string]any, error) {
	if strings.TrimSpace(stateDir) == "" {
		return []map[string]any{}, nil
	}
	entries, err := os.ReadDir(filepath.Join(stateDir, "tasks"))
	if errors.Is(err, os.ErrNotExist) {
		return []map[string]any{}, nil
	}
	if err != nil {
		return nil, err
	}
	type item struct {
		updated int64
		value   map[string]any
	}
	items := make([]item, 0, len(entries))
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		raw, err := os.ReadFile(filepath.Join(stateDir, "tasks", entry.Name(), "task.json"))
		if err != nil {
			continue
		}
		var task rawTask
		if json.Unmarshal(raw, &task) != nil || task.ID == "" {
			continue
		}
		items = append(items, item{
			updated: task.UpdatedAt,
			value: map[string]any{
				"task_id":      task.ID,
				"status":       task.Status,
				"mode":         task.Mode,
				"reason":       task.Reason,
				"error_code":   task.ErrorCode,
				"created_at":   task.CreatedAt,
				"updated_at":   task.UpdatedAt,
				"change_count": len(task.Changes),
				"denied_count": len(task.Denied),
			},
		})
	}
	sort.Slice(items, func(i, j int) bool { return items[i].updated > items[j].updated })
	if len(items) > 20 {
		items = items[:20]
	}
	out := make([]map[string]any, 0, len(items))
	for _, item := range items {
		out = append(out, item.value)
	}
	return out, nil
}

// WriteBundle 将诊断摘要写成新建 ZIP。目标已存在、为链接或命中敏感扫描时均拒绝写盘。
func WriteBundle(target string, report any) error {
	target = strings.TrimSpace(target)
	if target == "" {
		return errors.New("诊断包路径不能为空")
	}
	if err := validateTarget(target); err != nil {
		return err
	}
	reportBytes, err := json.MarshalIndent(report, "", "  ")
	if err != nil {
		return err
	}
	manifest := map[string]any{
		"format_version": 1,
		"report_sha256":  hex.EncodeToString(sha256Bytes(reportBytes)),
	}
	manifestBytes, err := json.MarshalIndent(manifest, "", "  ")
	if err != nil {
		return err
	}
	if err := scanSensitive(reportBytes); err != nil {
		return err
	}
	if err := scanSensitive(manifestBytes); err != nil {
		return err
	}

	abs, err := filepath.Abs(target)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(abs), 0o700); err != nil {
		return err
	}
	parentDir := filepath.Dir(abs)
	canonicalParent, err := filepath.EvalSymlinks(parentDir)
	if err != nil {
		return errors.New("诊断包父目录无法安全解析")
	}
	if !samePath(canonicalParent, parentDir) {
		return errors.New("诊断包父目录包含符号链接，拒绝写盘")
	}
	parentRoot, err := os.OpenRoot(canonicalParent)
	if err != nil {
		return errors.New("诊断包父目录无法安全打开")
	}
	defer parentRoot.Close()
	baseName := filepath.Base(abs)
	file, err := parentRoot.OpenFile(baseName, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return errors.New("诊断包目标已存在或无法安全创建")
	}
	removeOnError := true
	defer func() {
		_ = file.Close()
		if removeOnError {
			_ = parentRoot.Remove(baseName)
		}
	}()
	zw := zip.NewWriter(file)
	for name, data := range map[string][]byte{
		"doctor.json":   reportBytes,
		"manifest.json": manifestBytes,
	} {
		entry, err := zw.Create(name)
		if err != nil {
			return err
		}
		if _, err := entry.Write(data); err != nil {
			return err
		}
	}
	if err := zw.Close(); err != nil {
		return err
	}
	if err := file.Sync(); err != nil {
		return err
	}
	if err := file.Close(); err != nil {
		return err
	}
	removeOnError = false
	return nil
}

func sha256Bytes(data []byte) []byte {
	sum := sha256.Sum256(data)
	return sum[:]
}

func samePath(left, right string) bool {
	left = filepath.Clean(left)
	right = filepath.Clean(right)
	if runtime.GOOS == "windows" {
		return strings.EqualFold(left, right)
	}
	return left == right
}

func validateTarget(target string) error {
	abs, err := filepath.Abs(target)
	if err != nil {
		return err
	}
	parent := filepath.Dir(abs)
	for current := parent; ; current = filepath.Dir(current) {
		info, statErr := os.Lstat(current)
		if statErr == nil {
			if info.Mode()&os.ModeSymlink != 0 {
				return errors.New("诊断包父目录包含符号链接，拒绝写盘")
			}
		} else if !errors.Is(statErr, os.ErrNotExist) {
			return statErr
		}
		next := filepath.Dir(current)
		if next == current {
			break
		}
	}
	if info, statErr := os.Lstat(abs); statErr == nil {
		if info.Mode()&os.ModeSymlink != 0 {
			return errors.New("诊断包目标是符号链接，拒绝覆盖")
		}
		return errors.New("诊断包目标已存在，拒绝覆盖")
	} else if !errors.Is(statErr, os.ErrNotExist) {
		return statErr
	}
	return nil
}

func scanSensitive(data []byte) error {
	texts := []string{string(data)}
	var decoded any
	if err := json.Unmarshal(data, &decoded); err == nil {
		collectStrings(decoded, &texts)
	}
	text := strings.Join(texts, "\n")
	switch {
	case emailPattern.MatchString(text),
		bearerPattern.MatchString(text),
		oauthTokenPattern.MatchString(text),
		googleKeyPattern.MatchString(text),
		clientIDPattern.MatchString(text),
		clientSecretPattern.MatchString(text),
		userPathPattern.MatchString(text):
		return fmt.Errorf("诊断包脱敏扫描失败，拒绝写盘")
	default:
		return nil
	}
}

func collectStrings(value any, out *[]string) {
	switch item := value.(type) {
	case string:
		*out = append(*out, item)
	case []any:
		for _, child := range item {
			collectStrings(child, out)
		}
	case map[string]any:
		for key, child := range item {
			*out = append(*out, key)
			collectStrings(child, out)
		}
	}
}
