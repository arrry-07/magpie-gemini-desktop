package main

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/arrry-07/magpie-gemini-desktop/internal/auth"
	"github.com/arrry-07/magpie-gemini-desktop/internal/auth/material"
	"github.com/arrry-07/magpie-gemini-desktop/internal/auth/source"
	"github.com/arrry-07/magpie-gemini-desktop/internal/auth/store"
	"github.com/arrry-07/magpie-gemini-desktop/internal/autostart"
	"github.com/arrry-07/magpie-gemini-desktop/internal/backup"
	"github.com/arrry-07/magpie-gemini-desktop/internal/config"
	"github.com/arrry-07/magpie-gemini-desktop/internal/doctor"
	"github.com/arrry-07/magpie-gemini-desktop/internal/eval"
	"github.com/arrry-07/magpie-gemini-desktop/internal/gate"
	"github.com/arrry-07/magpie-gemini-desktop/internal/mcpserver"
	"github.com/arrry-07/magpie-gemini-desktop/internal/proto"
	"github.com/arrry-07/magpie-gemini-desktop/internal/remote"
	"github.com/arrry-07/magpie-gemini-desktop/internal/task"
)

var stateDirOverride string

func stateDir() string {
	if stateDirOverride != "" {
		return stateDirOverride
	}
	return config.DefaultStateDir()
}

func tokenPath() string { return filepath.Join(stateDir(), "token.dat") }

func newAuthManager() *auth.Manager {
	return auth.NewManager(store.NewDPAPIStore(tokenPath()), nil)
}

func randomDeviceID() string {
	var b [16]byte
	_, _ = rand.Read(b[:])
	b[6] = (b[6] & 0x0f) | 0x40
	b[8] = (b[8] & 0x3f) | 0x80
	return fmt.Sprintf("%08X-%04X-%04X-%04X-%012X", b[0:4], b[4:6], b[6:8], b[8:10], b[10:16])
}

func printJSON(v any) error {
	enc := json.NewEncoder(os.Stdout)
	enc.SetIndent("", "  ")
	return enc.Encode(v)
}

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintf(os.Stderr, "错误: %v\n", err)
		os.Exit(1)
	}
}

func run(args []string) error {
	if len(args) == 0 {
		printUsage()
		return nil
	}
	switch args[0] {
	case "auth":
		return runAuth(args[1:])
	case "folder":
		return runFolder(args[1:])
	case "serve":
		return runServe(args[1:])
	case "task":
		return runTask(args[1:])
	case "magpie":
		return runMagpie(args[1:])
	case "doctor":
		return runDoctor(args[1:])
	case "autostart":
		return runAutostart(args[1:])
	case "eval":
		return runEval(args[1:])
	case "probe":
		return runProbe(args[1:])
	case "help", "-h", "--help":
		printUsage()
		return nil
	default:
		return fmt.Errorf("未知命令: %s（运行 mgd help 查看可用命令）", args[0])
	}
}

func printUsage() {
	fmt.Println(`mgd - magpie-gemini-desktop (v0.1 MVP)

用法:
  mgd auth sources | status | import | login | logout
  mgd folder add [--mode ro|rw] [--name <alias>] <path>
  mgd folder list
  mgd folder remove <name-or-path>
  mgd serve [--port <n>]
  mgd task list
  mgd task restore <task-id>
  mgd magpie install [--print]
  mgd magpie uninstall [--print]
  mgd doctor [--bundle <path.zip>]
  mgd autostart status
  mgd autostart install [--print]
  mgd autostart uninstall [--print]
  mgd eval
  mgd probe register | list-devices | unregister | usage | task

说明: 仓库不内置 Google 客户端秘密，绝不读取官方应用 Cookie/私有数据库；文件夹授权只能由用户在命令行修改。`)
}

func runEval(args []string) error {
	if len(args) != 0 {
		return errors.New("用法: mgd eval")
	}
	return printJSON(eval.Run())
}

func runFolder(args []string) error {
	if len(args) == 0 {
		return errors.New("缺少 folder 子命令（add / list / remove）")
	}
	sd := stateDir()
	switch args[0] {
	case "list":
		cfg, err := config.Load(sd)
		if err != nil {
			return err
		}
		return printJSON(cfg.Folders)
	case "add":
		fs := flag.NewFlagSet("folder add", flag.ContinueOnError)
		mode := fs.String("mode", config.ModeReadOnly, "授权模式: ro（默认只读）或 rw")
		name := fs.String("name", "", "可选别名（默认取文件夹名）")
		if err := fs.Parse(args[1:]); err != nil {
			return err
		}
		if fs.NArg() != 1 {
			return errors.New("用法: mgd folder add [--mode ro|rw] [--name <alias>] <path>")
		}
		var entry config.FolderAuth
		if err := config.Update(sd, func(cfg *config.Config) error {
			var aerr error
			entry, aerr = cfg.AddFolder(fs.Arg(0), *name, *mode, sd)
			return aerr
		}); err != nil {
			return err
		}
		return printJSON(entry)
	case "remove":
		if len(args) < 2 {
			return errors.New("用法: mgd folder remove <name-or-path>")
		}
		if err := config.Update(sd, func(cfg *config.Config) error {
			if !cfg.RemoveFolder(args[1]) {
				return fmt.Errorf("未找到授权文件夹: %s", args[1])
			}
			return nil
		}); err != nil {
			return err
		}
		fmt.Println("已移除文件夹授权。")
		return nil
	default:
		return fmt.Errorf("未知 folder 子命令: %s", args[0])
	}
}

type remoteRunner struct {
	cfg     *config.Config
	authMgr *auth.Manager
}

func (r *remoteRunner) RunTask(ctx context.Context, req task.RunRequest) (task.RunResult, error) {
	c := remote.NewClient(remote.Options{
		DeviceID:         r.cfg.DeviceID,
		DeviceName:       r.cfg.DeviceName,
		Locale:           r.cfg.Locale,
		TimeZone:         r.cfg.TimeZone,
		ConnectedFolders: []string{req.Folder.Path},
		ToolDeclarations: req.Gate.Declarations(),
		Handler:          req.Gate,
		Tokens:           r.authMgr,
	}, nil)
	if _, err := c.RegisterDevice(ctx); err != nil {
		return task.RunResult{ErrorCode: "channel_unavailable"}, err
	}
	defer func() {
		cleanCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		_ = c.UnregisterDevice(cleanCtx)
	}()

	streamCtx, streamCancel := context.WithCancel(ctx)
	defer streamCancel()
	var once sync.Once
	var streamDone chan struct{}
	startStream := func(convID string) {
		if convID == "" {
			return
		}
		once.Do(func() {
			streamDone = make(chan struct{})
			if req.OnConvID != nil {
				req.OnConvID(convID)
			}
			go func() {
				defer close(streamDone)
				_ = c.RunRemoteToolStream(streamCtx, convID, "")
			}()
		})
	}
	qRes, err := c.ProcessQuery(ctx, proto.ChatQueryParams{
		Text:                 req.Prompt,
		AgentTask:            true,
		TargetDeviceID:       r.cfg.DeviceID,
		TargetDeviceName:     r.cfg.DeviceName,
		TargetIsLocalSession: true,
		Locale:               r.cfg.Locale,
	}, func(ch proto.ChatStreamChunk) {
		startStream(ch.ConversationID)
	})
	if err != nil {
		streamCancel()
		if streamDone != nil {
			<-streamDone
		}
		return task.RunResult{ErrorCode: "upstream_rejected"}, err
	}
	if streamDone != nil {
		grace := time.NewTimer(15 * time.Second)
		select {
		case <-streamDone:
			grace.Stop()
		case <-ctx.Done():
			grace.Stop()
			streamCancel()
			<-streamDone
		case <-grace.C:
			streamCancel()
			<-streamDone
		}
	}
	return task.RunResult{ConversationID: qRes.ConversationID, Reply: qRes.Text}, nil
}

func runServe(args []string) error {
	fs := flag.NewFlagSet("serve", flag.ContinueOnError)
	sd := stateDir()
	// 跨进程单例锁：防止两个 mgd serve 同时运行并并发写入同一授权目录。
	serveLock, err := config.AcquireLock(sd, "serve.lock")
	if err != nil {
		return fmt.Errorf("已有 mgd serve 实例运行中: %w", err)
	}
	defer serveLock.Release()
	cfg, err := config.Load(sd)
	if err != nil {
		return err
	}
	port := fs.Int("port", cfg.Port, "仅监听 127.0.0.1 的端口")
	if err := fs.Parse(args); err != nil {
		return err
	}
	cfg.Port = *port
	tok, _ := cfg.EnsureAPIToken()
	if err := cfg.Save(sd); err != nil {
		return err
	}

	mgr := newAuthManager()
	g := gate.New()
	eng, err := task.NewEngine(sd, cfg, g, &remoteRunner{cfg: cfg, authMgr: mgr})
	if err != nil {
		return err
	}
	srv := &mcpserver.Server{
		Port:     cfg.Port,
		APIToken: tok,
		Cfg:      cfg,
		Engine:   eng,
		StatusFn: func() map[string]any {
			_, authErr := mgr.Metadata()
			return map[string]any{
				"logged_in":   authErr == nil,
				"folders":     len(cfg.Folders),
				"active_task": eng.ActiveTaskID(),
				"quota":       "unknown",
			}
		},
	}
	addr := fmt.Sprintf("127.0.0.1:%d", cfg.Port)
	fmt.Printf("mgd MCP 服务已启动: http://%s/mcp （仅本机回环，需 Authorization Bearer 密钥）\n", addr)
	httpSrv := &http.Server{
		Addr:              addr,
		Handler:           srv.Handler(),
		ReadHeaderTimeout: 10 * time.Second,
	}
	return httpSrv.ListenAndServe()
}

func runTask(args []string) error {
	if len(args) == 0 {
		return errors.New("缺少 task 子命令（list / restore）")
	}
	sd := stateDir()
	cfg, err := config.Load(sd)
	if err != nil {
		return err
	}
	eng, err := task.NewEngine(sd, cfg, gate.New(), nil)
	if err != nil {
		return err
	}
	switch args[0] {
	case "list":
		return printJSON(eng.List())
	case "restore":
		if len(args) < 2 {
			return errors.New("用法: mgd task restore <task-id>")
		}
		rec, err := eng.Get(args[1])
		if err != nil {
			return err
		}
		res, err := backup.Restore(eng.TaskDir(rec.ID), rec.FolderPath)
		if err != nil {
			return err
		}
		return printJSON(res)
	default:
		return fmt.Errorf("未知 task 子命令: %s", args[0])
	}
}

func runMagpie(args []string) error {
	if len(args) == 0 {
		return errors.New("用法: mgd magpie install [--print] 或 mgd magpie uninstall [--print]")
	}
	if args[0] != "install" && args[0] != "uninstall" {
		return fmt.Errorf("未知 magpie 子命令: %s", args[0])
	}
	fs := flag.NewFlagSet("magpie "+args[0], flag.ContinueOnError)
	printOnly := fs.Bool("print", false, "仅打印登记命令，不实际执行")
	if err := fs.Parse(args[1:]); err != nil {
		return err
	}
	if fs.NArg() != 0 {
		return errors.New("magpie 子命令不接受位置参数")
	}
	if args[0] == "uninstall" {
		fmt.Println("magpie library mcp remove gemini-desktop --local")
		if *printOnly {
			fmt.Println("仅打印卸载命令，未修改本机配置。")
		} else {
			fmt.Println("已输出 Magpie 卸载指引；本地 mgd 配置和认证材料保留。")
		}
		return nil
	}
	sd := stateDir()
	cfg, err := config.Load(sd)
	if err != nil {
		return err
	}
	if !*printOnly {
		if _, created := cfg.EnsureAPIToken(); created {
			if err := cfg.Save(sd); err != nil {
				return err
			}
		}
	}
	url := fmt.Sprintf("http://127.0.0.1:%d/mcp", cfg.Port)
	// 安全边界：绝不把 Bearer 密钥放进子进程 argv 或打印到 stdout。
	fmt.Printf("magpie library mcp add gemini-desktop %s header=Authorization=\"Bearer <API_TOKEN_FROM_CONFIG_JSON>\" --local\n", url)
	fmt.Println("提示：请在 Magpie 中按需执行上述命令，并从本机配置安全读取访问密钥。")
	if *printOnly {
		fmt.Println("仅打印登记命令，未生成或保存本机访问密钥。")
		return nil
	}
	fmt.Println("已准备本机访问密钥；未自动调用 Magpie 外部命令。")
	return nil
}

func runDoctor(args []string) error {
	fs := flag.NewFlagSet("doctor", flag.ContinueOnError)
	bundlePath := fs.String("bundle", "", "导出脱敏诊断包 ZIP 路径")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() != 0 {
		return errors.New("用法: mgd doctor [--bundle <path.zip>]")
	}
	sd := stateDir()
	cfg, cfgErr := config.Load(sd)
	mgr := newAuthManager()
	meta, authErr := mgr.Metadata()

	authStatus := doctor.AuthSummary{OK: authErr == nil}
	if authErr != nil {
		authStatus.Hint = "auth_required"
	} else {
		authStatus.Source = string(meta.Source)
		if !meta.ExpiresAt.IsZero() {
			authStatus.ExpiresAt = meta.ExpiresAt.UTC().Format(time.RFC3339)
		}
		authStatus.HasRefresh = meta.HasRefresh
		authStatus.ScopeDigest = meta.ScopeDigest
	}

	cfgSummary := doctor.ConfigSummary{OK: cfgErr == nil}
	if cfgErr == nil && cfg != nil {
		cfgSummary.FolderCount = len(cfg.Folders)
		cfgSummary.FolderModes = make([]string, 0, len(cfg.Folders))
		for _, folder := range cfg.Folders {
			cfgSummary.FolderModes = append(cfgSummary.FolderModes, folder.Mode)
		}
		cfgSummary.Port = cfg.Port
		cfgSummary.HasAPIToken = cfg.APIToken != ""
	}
	report, err := doctor.BuildReport(doctor.Options{
		StateDir:  sd,
		Platform:  runtime.GOOS,
		GoVersion: runtime.Version(),
		Config:    cfgSummary,
		Auth:      authStatus,
		Sources:   source.Discover(),
		Quota:     "unknown",
		Channel:   "not_probed_offline",
	})
	if err != nil {
		return err
	}
	if strings.TrimSpace(*bundlePath) != "" {
		if err := doctor.WriteBundle(*bundlePath, report); err != nil {
			return err
		}
		fmt.Println("脱敏诊断包已生成。")
		return nil
	}
	return printJSON(report)
}

func runAutostart(args []string) error {
	if len(args) == 0 {
		return errors.New("缺少 autostart 子命令（status / install / uninstall）")
	}
	fs := flag.NewFlagSet("autostart "+args[0], flag.ContinueOnError)
	printOnly := fs.Bool("print", false, "仅打印计划，不修改当前用户自启目录")
	if err := fs.Parse(args[1:]); err != nil {
		return err
	}
	if fs.NArg() != 0 {
		return errors.New("autostart 子命令不接受位置参数")
	}
	dir, err := autostart.DefaultStartupDir()
	if err != nil {
		return err
	}
	switch args[0] {
	case "status":
		installed, err := autostart.Status(dir)
		if err != nil {
			return err
		}
		return printJSON(map[string]any{"installed": installed})
	case "install":
		if *printOnly {
			fmt.Println("当前用户登录自启计划：创建 mgd 自启项并启动 mgd serve。")
			fmt.Println("仅打印计划，未修改真实 Startup 目录。")
			return nil
		}
		exe, err := os.Executable()
		if err != nil {
			return err
		}
		if err := autostart.Install(dir, exe); err != nil {
			return err
		}
		fmt.Println("已安装当前用户级登录自启项。")
		return nil
	case "uninstall":
		if *printOnly {
			fmt.Println("当前用户登录自启计划：删除 mgd 自启项并保留项目配置。")
			fmt.Println("仅打印计划，未修改真实 Startup 目录。")
			return nil
		}
		if err := autostart.Uninstall(dir); err != nil {
			return err
		}
		fmt.Println("已卸载当前用户级登录自启项。")
		return nil
	default:
		return fmt.Errorf("未知 autostart 子命令: %s", args[0])
	}
}

func runAuth(args []string) error {
	if len(args) == 0 {
		return errors.New("缺少 auth 子命令（sources / status / import / login / logout）")
	}
	mgr := newAuthManager()
	switch args[0] {
	case "sources":
		return printJSON(source.Discover())
	case "status":
		meta, err := mgr.Metadata()
		if err != nil {
			return err
		}
		return printJSON(meta)
	case "logout":
		if err := mgr.Logout(); err != nil {
			return err
		}
		fmt.Println("已删除本地 DPAPI 加密认证材料。")
		return nil
	case "import":
		fs := flag.NewFlagSet("auth import", flag.ContinueOnError)
		src := fs.String("source", "", "来源: gemini-cli")
		file := fs.String("file", "", "显式凭据 JSON 文件路径")
		acctRef := fs.String("account-ref", "", "本地脱敏标签（勿填邮箱）")
		if err := fs.Parse(args[1:]); err != nil {
			return err
		}
		switch material.SourceKind(*src) {
		case material.SourceOfficialApp:
			return source.UnavailableSourceError(material.SourceOfficialApp, "无公开非接管交接接口")
		case material.SourceCockpit:
			return source.UnavailableSourceError(material.SourceCockpit, "CLI 不支持 Gemini/Windows 桌面端平台")
		case material.SourceGeminiCLI:
			mat, err := source.ImportGeminiCLIFile(*file, *acctRef)
			if err != nil {
				return err
			}
			if err := mgr.Save(mat); err != nil {
				return err
			}
			return printJSON(mat.Metadata())
		default:
			return fmt.Errorf("不支持的导入来源: %q（仅支持 gemini-cli）", *src)
		}
	case "login":
		fs := flag.NewFlagSet("auth login", flag.ContinueOnError)
		src := fs.String("source", "", "来源: browser-oauth")
		acctRef := fs.String("account-ref", "", "本地脱敏标签（勿填邮箱）")
		noBrowser := fs.Bool("no-browser", false, "仅打印登录链接，不自动拉起浏览器")
		if err := fs.Parse(args[1:]); err != nil {
			return err
		}
		switch material.SourceKind(*src) {
		case material.SourceOfficialApp:
			return source.UnavailableSourceError(material.SourceOfficialApp, "无公开非接管交接接口")
		case material.SourceCockpit:
			return source.UnavailableSourceError(material.SourceCockpit, "无公开登录交接接口")
		case material.SourceBrowserOAuth:
			cfg, err := source.LoadOAuthConfigFromEnv()
			if err != nil {
				return err
			}
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
			defer cancel()
			mat, err := source.LoginBrowserOAuth(ctx, cfg, *acctRef, !*noBrowser, func(u string) {
				fmt.Printf("请在浏览器打开以下链接完成授权:\n%s\n", u)
			})
			if err != nil {
				return err
			}
			if err := mgr.Save(mat); err != nil {
				return err
			}
			return printJSON(mat.Metadata())
		default:
			return fmt.Errorf("不支持的登录来源: %q（当前仅支持 browser-oauth）", *src)
		}
	default:
		return fmt.Errorf("未知 auth 子命令: %s", args[0])
	}
}

func runProbe(args []string) error {
	if len(args) == 0 {
		return errors.New("缺少 probe 子命令（register / list-devices / unregister / usage / task）")
	}
	mgr := newAuthManager()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	switch args[0] {
	case "register":
		fs := flag.NewFlagSet("probe register", flag.ContinueOnError)
		devID := fs.String("device-id", randomDeviceID(), "设备 ID（默认随机生成，勿提交仓库）")
		devName := fs.String("device-name", "mgd-m0-probe", "设备显示名")
		clientType := fs.Int("client-type", 0, "RequestMetadata client_type（0=不指定，21=macOS 对照）")
		targetSurface := fs.Int("target-surface", 0, "target_surface（0=不指定，9=GEMINI_MACOS 对照）")
		enableRemoteCmd := fs.Bool("enable-remote-cmd", false, "H3 实验用：是否开启 enable_remote_command")
		findFolders := fs.Bool("find-folders-consent", false, "是否开启 find_folders_consented")
		networkPolicy := fs.Int("network-policy", 0, "H3 实验用：network_access_policy（0=关闭，3=ALWAYS）")
		if err := fs.Parse(args[1:]); err != nil {
			return err
		}
		c := remote.NewClient(remote.Options{
			DeviceID:             *devID,
			DeviceName:           *devName,
			ClientType:           int32(*clientType),
			TargetSurface:        int32(*targetSurface),
			EnableRemoteCommand:  *enableRemoteCmd,
			FindFoldersConsented: *findFolders,
			NetworkAccessPolicy:  int32(*networkPolicy),
			Tokens:               mgr,
		}, nil)
		res, err := c.RegisterDevice(ctx)
		if err != nil {
			return err
		}
		return printJSON(map[string]any{
			"registered":           true,
			"target_surface":       res.TargetSurface,
			"has_delivery_address": res.DeliveryAddress != "",
			"has_fcm_token":        res.FCMToken != "",
			"app_version":          res.AppVersion,
		})
	case "list-devices":
		fs := flag.NewFlagSet("probe list-devices", flag.ContinueOnError)
		devID := fs.String("device-id", randomDeviceID(), "请求元数据设备 ID")
		clientType := fs.Int("client-type", 0, "RequestMetadata client_type")
		targetSurface := fs.Int("target-surface", 0, "target_surface")
		if err := fs.Parse(args[1:]); err != nil {
			return err
		}
		c := remote.NewClient(remote.Options{
			DeviceID:      *devID,
			ClientType:    int32(*clientType),
			TargetSurface: int32(*targetSurface),
			Tokens:        mgr,
		}, nil)
		devs, err := c.ListDevices(ctx)
		if err != nil {
			return err
		}
		out := make([]map[string]any, 0, len(devs))
		for _, d := range devs {
			out = append(out, map[string]any{
				"device_name":    d.DeviceName,
				"remote_enabled": d.RemoteEnabled,
				"tool_count":     d.ToolCount,
				"folder_count":   len(d.Folders),
			})
		}
		return printJSON(out)
	case "unregister":
		fs := flag.NewFlagSet("probe unregister", flag.ContinueOnError)
		devID := fs.String("device-id", "", "要注销的设备 ID")
		clientType := fs.Int("client-type", 0, "RequestMetadata client_type")
		targetSurface := fs.Int("target-surface", 0, "target_surface")
		if err := fs.Parse(args[1:]); err != nil {
			return err
		}
		if *devID == "" {
			return errors.New("必须指定 --device-id")
		}
		c := remote.NewClient(remote.Options{
			DeviceID:      *devID,
			ClientType:    int32(*clientType),
			TargetSurface: int32(*targetSurface),
			Tokens:        mgr,
		}, nil)
		if err := c.UnregisterDevice(ctx); err != nil {
			return err
		}
		fmt.Println("已注销设备。")
		return nil
	case "usage":
		fs := flag.NewFlagSet("probe usage", flag.ContinueOnError)
		devID := fs.String("device-id", randomDeviceID(), "请求元数据设备 ID")
		clientType := fs.Int("client-type", 0, "RequestMetadata client_type")
		if err := fs.Parse(args[1:]); err != nil {
			return err
		}
		c := remote.NewClient(remote.Options{
			DeviceID:   *devID,
			ClientType: int32(*clientType),
			Tokens:     mgr,
		}, nil)
		info, err := c.GetUsageInfo(ctx)
		if err != nil {
			return err
		}
		return printJSON(info)
	case "task":
		fs := flag.NewFlagSet("probe task", flag.ContinueOnError)
		folder := fs.String("folder", "", "专用空测试文件夹路径")
		prompt := fs.String("prompt", "Write test.txt with content ok", "M0-5 测试任务提示词")
		devID := fs.String("device-id", randomDeviceID(), "设备 ID")
		devName := fs.String("device-name", "mgd-m0-probe", "设备显示名")
		clientType := fs.Int("client-type", 0, "RequestMetadata client_type")
		targetSurface := fs.Int("target-surface", 0, "target_surface")
		remoteDevType := fs.Int("remote-device-type", 0, "remote_device_target.device_type")
		if err := fs.Parse(args[1:]); err != nil {
			return err
		}
		if *folder == "" {
			return errors.New("必须通过 --folder 指定专用的空测试文件夹")
		}
		handler, err := newProbeHandler(*folder)
		if err != nil {
			return err
		}
		defer handler.Close()

		taskCtx, taskCancel := context.WithTimeout(context.Background(), 2*time.Minute)
		defer taskCancel()
		c := remote.NewClient(remote.Options{
			DeviceID:         *devID,
			DeviceName:       *devName,
			ClientType:       int32(*clientType),
			TargetSurface:    int32(*targetSurface),
			ConnectedFolders: []string{*folder},
			ToolDeclarations: handler.Declarations(),
			Handler:          handler,
			Tokens:           mgr,
		}, nil)
		if _, err := c.RegisterDevice(taskCtx); err != nil {
			return fmt.Errorf("注册设备失败: %w", err)
		}
		defer func() {
			cleanCtx, cleanCancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cleanCancel()
			_ = c.UnregisterDevice(cleanCtx)
		}()

		streamCtx, streamCancel := context.WithCancel(taskCtx)
		defer streamCancel()
		var streamOnce sync.Once
		var streamDone chan struct{}
		var streamErrMu sync.Mutex
		var streamErr error
		startStream := func(convID string) {
			if convID == "" {
				return
			}
			streamOnce.Do(func() {
				streamDone = make(chan struct{})
				go func() {
					defer close(streamDone)
					if err := c.RunRemoteToolStream(streamCtx, convID, ""); err != nil && streamCtx.Err() == nil {
						streamErrMu.Lock()
						streamErr = err
						streamErrMu.Unlock()
					}
				}()
			})
		}

		qRes, err := c.ProcessQuery(taskCtx, proto.ChatQueryParams{
			Text:                 *prompt,
			AgentTask:            true,
			TargetDeviceID:       *devID,
			TargetDeviceName:     *devName,
			TargetIsLocalSession: true,
			TargetDeviceType:     int32(*remoteDevType),
		}, func(ch proto.ChatStreamChunk) {
			startStream(ch.ConversationID)
		})
		if err != nil {
			streamCancel()
			if streamDone != nil {
				<-streamDone
			}
			return fmt.Errorf("ProcessQuery 失败: %w", err)
		}
		if streamDone != nil {
			grace := time.NewTimer(15 * time.Second)
			select {
			case <-streamDone:
				grace.Stop()
			case <-taskCtx.Done():
				grace.Stop()
				streamCancel()
				<-streamDone
			case <-grace.C:
				streamCancel()
				<-streamDone
			}
		} else {
			streamCancel()
		}
		streamErrMu.Lock()
		sErr := streamErr
		streamErrMu.Unlock()
		out := map[string]any{
			"conversation_id":   qRes.ConversationID,
			"model_attribution": qRes.ModelAttribution,
			"tree_completed":    qRes.TreeCompleted,
			"has_text":          qRes.Text != "",
		}
		if sErr != nil {
			out["stream_error"] = sErr.Error()
		}
		return printJSON(out)
	default:
		return fmt.Errorf("未知 probe 子命令: %s", args[0])
	}
}
