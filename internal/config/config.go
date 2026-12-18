package config

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

const (
	ModeReadOnly  = "ro"
	ModeReadWrite = "rw"
	DefaultPort   = 18789
	DefaultMaxSZ  = 2 * 1024 * 1024 // 2 MiB
)

// FolderAuth 表示用户通过命令行显式授权的一个本地文件夹。
type FolderAuth struct {
	Name string `json:"name"`
	Path string `json:"path"`
	Mode string `json:"mode"` // "ro" 或 "rw"
}

// Config 保存在 %LOCALAPPDATA%\magpie-gemini-desktop\config.json 中。
type Config struct {
	Port       int          `json:"port"`
	APIToken   string       `json:"api_token,omitempty"`
	DeviceID   string       `json:"device_id,omitempty"`
	DeviceName string       `json:"device_name,omitempty"`
	Locale     string       `json:"locale,omitempty"`
	TimeZone   string       `json:"time_zone,omitempty"`
	MaxFileSZ  int64        `json:"max_file_size,omitempty"`
	Folders    []FolderAuth `json:"folders"`
}

// DefaultStateDir 返回默认状态目录。
func DefaultStateDir() string {
	if base := os.Getenv("LOCALAPPDATA"); base != "" {
		return filepath.Join(base, "magpie-gemini-desktop")
	}
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		return filepath.Join(home, ".magpie-gemini-desktop")
	}
	return ".magpie-gemini-desktop"
}

func configPath(stateDir string) string {
	return filepath.Join(stateDir, "config.json")
}

// DefaultConfig 返回带安全默认值的配置（默认端口回环、无授权文件夹）。
func DefaultConfig() *Config {
	return &Config{
		Port:       DefaultPort,
		DeviceID:   randomUUID(),
		DeviceName: "magpie-gemini-desktop",
		Locale:     "zh-CN",
		TimeZone:   "Asia/Shanghai",
		MaxFileSZ:  DefaultMaxSZ,
		Folders:    []FolderAuth{},
	}
}

// Load 读取 stateDir 下的 config.json；不存在时返回默认配置（不自动写盘）。
func Load(stateDir string) (*Config, error) {
	data, err := os.ReadFile(configPath(stateDir))
	if errors.Is(err, os.ErrNotExist) {
		return DefaultConfig(), nil
	}
	if err != nil {
		return nil, err
	}
	var cfg Config
	if err := json.Unmarshal(data, &cfg); err != nil {
		return nil, fmt.Errorf("config.json 格式无效: %w", err)
	}
	if cfg.Port <= 0 || cfg.Port > 65535 {
		cfg.Port = DefaultPort
	}
	if cfg.MaxFileSZ <= 0 {
		cfg.MaxFileSZ = DefaultMaxSZ
	}
	if cfg.DeviceID == "" {
		cfg.DeviceID = randomUUID()
	}
	if cfg.DeviceName == "" {
		cfg.DeviceName = "magpie-gemini-desktop"
	}
	if cfg.Locale == "" {
		cfg.Locale = "zh-CN"
	}
	if cfg.TimeZone == "" {
		cfg.TimeZone = "Asia/Shanghai"
	}
	if cfg.Folders == nil {
		cfg.Folders = []FolderAuth{}
	}
	return &cfg, nil
}

// Update 在单次持有的跨进程排他锁内执行 Load -> fn -> Save，消除读改写竞态窗口。
func Update(stateDir string, fn func(*Config) error) error {
	lock, err := AcquireLock(stateDir, "config.lock")
	if err != nil {
		return err
	}
	defer lock.Release()
	cfg, err := Load(stateDir)
	if err != nil {
		return err
	}
	if err := fn(cfg); err != nil {
		return err
	}
	return cfg.saveUnlocked(stateDir)
}

// Save 使用跨进程排他锁原子写入 config.json，防止 folder add 与 serve 并发丢更新。
func (c *Config) Save(stateDir string) error {
	lock, err := AcquireLock(stateDir, "config.lock")
	if err != nil {
		return err
	}
	defer lock.Release()
	return c.saveUnlocked(stateDir)
}

func (c *Config) saveUnlocked(stateDir string) error {
	if err := os.MkdirAll(stateDir, 0o700); err != nil {
		return err
	}
	data, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	f, err := os.CreateTemp(stateDir, ".config-*.tmp")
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
	if err := replaceAtomic(tmp, configPath(stateDir)); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return nil
}

// EnsureAPIToken 确保本机 MCP 访问密钥已生成（32 随机字节 hex）。
func (c *Config) EnsureAPIToken() (string, bool) {
	if strings.TrimSpace(c.APIToken) != "" {
		return c.APIToken, false
	}
	b := make([]byte, 32)
	_, _ = rand.Read(b)
	c.APIToken = hex.EncodeToString(b)
	return c.APIToken, true
}

// ValidateFolderPath 校验 FR-12：拒绝盘符根目录、系统目录、用户主目录本身与状态目录。
func ValidateFolderPath(rawPath, stateDir string) (string, error) {
	if strings.TrimSpace(rawPath) == "" {
		return "", errors.New("文件夹路径不能为空")
	}
	abs, err := filepath.Abs(rawPath)
	if err != nil {
		return "", err
	}
	if resolved, err := filepath.EvalSymlinks(abs); err == nil {
		abs = resolved
	}
	info, err := os.Stat(abs)
	if err != nil {
		return "", fmt.Errorf("文件夹不可访问: %w", err)
	}
	if !info.IsDir() {
		return "", errors.New("目标路径不是文件夹")
	}
	clean := filepath.Clean(abs)

	// 1. 拒绝盘符根目录或文件系统根目录。
	vol := filepath.VolumeName(clean)
	rest := strings.TrimPrefix(clean, vol)
	if rest == "" || rest == `\` || rest == "/" {
		return "", errors.New("禁止授权盘符根目录或系统根目录")
	}
	// 2. 拒绝用户主目录本身。
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		if samePath(clean, home) {
			return "", errors.New("禁止授权用户主目录本身")
		}
	}
	// 3. 拒绝本项目状态目录及其子目录（防止 AI 读/改 config.json 或 token.dat）。
	if stateDir != "" {
		if absState, err := filepath.Abs(stateDir); err == nil {
			if isWithin(clean, absState) {
				return "", errors.New("禁止授权本项目状态目录")
			}
		}
	}
	// 4. 拒绝常见系统目录。
	if runtime.GOOS == "windows" {
		for _, env := range []string{"WINDIR", "SystemRoot", "ProgramFiles", "ProgramFiles(x86)", "ProgramData"} {
			if sysDir := os.Getenv(env); sysDir != "" && isWithin(clean, sysDir) {
				return "", errors.New("禁止授权系统目录")
			}
		}
	} else {
		for _, sysDir := range []string{"/etc", "/bin", "/sbin", "/usr", "/var", "/sys", "/proc", "/dev"} {
			if isWithin(clean, sysDir) {
				return "", errors.New("禁止授权系统目录")
			}
		}
	}
	return clean, nil
}

// AddFolder 添加或更新一个授权文件夹；mode 缺省为只读（FR-10）。
func (c *Config) AddFolder(rawPath, name, mode, stateDir string) (FolderAuth, error) {
	if mode == "" {
		mode = ModeReadOnly
	}
	if mode != ModeReadOnly && mode != ModeReadWrite {
		return FolderAuth{}, fmt.Errorf("无效授权模式 %q（仅允许 ro 或 rw）", mode)
	}
	clean, err := ValidateFolderPath(rawPath, stateDir)
	if err != nil {
		return FolderAuth{}, err
	}
	alias := strings.TrimSpace(name)
	if alias == "" {
		alias = filepath.Base(clean)
	}
	entry := FolderAuth{Name: alias, Path: clean, Mode: mode}
	for i, existing := range c.Folders {
		if samePath(existing.Path, clean) || strings.EqualFold(existing.Name, alias) {
			c.Folders[i] = entry
			return entry, nil
		}
	}
	c.Folders = append(c.Folders, entry)
	return entry, nil
}

// RemoveFolder 按别名或路径移除授权文件夹。
func (c *Config) RemoveFolder(target string) bool {
	t := strings.TrimSpace(target)
	if t == "" {
		return false
	}
	abs, _ := filepath.Abs(t)
	for i, f := range c.Folders {
		if strings.EqualFold(f.Name, t) || samePath(f.Path, t) || (abs != "" && samePath(f.Path, abs)) {
			c.Folders = append(c.Folders[:i], c.Folders[i+1:]...)
			return true
		}
	}
	return false
}

// ResolveFolder 按别名或绝对路径查找已授权文件夹。
func (c *Config) ResolveFolder(target string) (FolderAuth, bool) {
	t := strings.TrimSpace(target)
	if t == "" {
		return FolderAuth{}, false
	}
	abs, _ := filepath.Abs(t)
	for _, f := range c.Folders {
		if strings.EqualFold(f.Name, t) || samePath(f.Path, t) || (abs != "" && samePath(f.Path, abs)) {
			return f, true
		}
	}
	return FolderAuth{}, false
}

func samePath(a, b string) bool {
	ca, cb := filepath.Clean(a), filepath.Clean(b)
	if runtime.GOOS == "windows" {
		return strings.EqualFold(ca, cb)
	}
	return ca == cb
}

func isWithin(target, parent string) bool {
	ct := filepath.Clean(target)
	cp := strings.TrimRight(filepath.Clean(parent), string(os.PathSeparator))
	if runtime.GOOS == "windows" {
		lct, lcp := strings.ToLower(ct), strings.ToLower(cp)
		return lct == lcp || strings.HasPrefix(lct, lcp+`\`)
	}
	return ct == cp || strings.HasPrefix(ct, cp+"/")
}

func randomUUID() string {
	var b [16]byte
	_, _ = rand.Read(b[:])
	b[6] = (b[6] & 0x0f) | 0x40
	b[8] = (b[8] & 0x3f) | 0x80
	return fmt.Sprintf("%08X-%04X-%04X-%04X-%012X", b[0:4], b[4:6], b[6:8], b[8:10], b[10:16])
}
