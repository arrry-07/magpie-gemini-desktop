# Project State

| 项 | 内容 |
|---|---|
| 更新时间 | 2026-12-19 |
| 当前阶段 | M0 真机认证探测完成并触发 M0-6 停止门，离线 M1~M4 发布前工程已完成并通过独立复审，等待 M0-A5 真机定案 |
| 当前门禁 | 真机 H1~H8 验证仍需任一反重力被封禁/非主力测试账号的桌面/CLI 域凭据；离线 MVP 已可构建、运行模拟云端全链路单测与本地 MCP 服务 |
| 测试账号 | `hjbc`，只用于 M0，禁止写入仓库和日志 |
| 项目目录 | `D:\\codex\\magpie-gemini-desktop` |

## 已完成

- 建立 GitHub 公开仓库、MIT 许可证、贡献和安全报告入口。
- 建立 PRD、总体架构和路线图。
- 确定以 `KyongSik-Yoon/gemini-desktop-linux` 的 Go 协议部分为基座，参考 `xxnuo/gemini-desktop-linux` 的文件安全思路。
- 确定对外提供 MCP 任务工具，不做普通模型反代。
- 确定 v0.1 不执行命令、不删除或移动文件、不操作鼠标键盘。
- 确定授权只能由用户在命令行设置，写入必须先过 `gate`、备份和原子替换。
- 补充认证来源方案，区分官方 Windows Gemini 应用、Gemini CLI、Cockpit 和浏览器 OAuth。
- 完成 M0-0 只读认证来源盘点并产出脱敏报告 `docs/20261219-m0-0-auth-inventory.md`。
- 完成 M0-1：建立 `go.mod`（仅 `internal/remote` 依赖 `golang.org/x/net v0.62.0`，其余纯标准库），移植 `internal/proto`（默认关闭远程命令与网络访问、`ClientType`/`TargetSurface` 可配置）与 `internal/auth`（`material`/`store` Windows DPAPI/`source` 显式导入与无内置秘密 OAuth/`manager` singleflight 刷新），已登记 `THIRD_PARTY_NOTICES.md`。
- 完成 M0-2：建立 `internal/remote` 并通过 `ToolHandler` 接口彻底剥离 `tools`/`mcp`/`cua`/`scotty` 依赖，新增 `ProcessQuery` 最小流与 `cmd/mgd` M0 探针（含 `os.Root` + `O_EXCL` 禁覆盖 + Windows 句柄校验）。
- 经 `codex/gpt-6.3-astra`（`high`）快审并修复全部 5 项 P1 + 1 项 P2：Windows `MoveFileExW` 原子覆盖替换、`Logout` 代际号与刷新取消防并发回写、`google_accounts.json` 规范路径与硬链接拦截、`probe_handler` 硬链接与敏感真实名校验、`probe task` 等待工具流结束（15s 宽限）、`baseURL` 强制 HTTPS。
- 按维护者特批完成离线 M1~M3 MVP：`internal/config`（授权校验与 `config.lock`/`serve.lock` 跨进程排他锁）、`internal/backup`（备份、审计、真实改动清单、防硬链接原子 `Restore`）、`internal/fsx`（`os.Root` + 架构 §6.1 三条补强 + UTF-8/UTF-16 BOM/CRLF 保留 + 敏感/受保护目录拦截）、`internal/gate`（来源校验、白名单、只读/读写锁、读后写指纹、取消原子串行）、`internal/task`（持久化、`interrupted` 恢复、同目录写锁、45s 有界等待、取消）、`internal/mockcloud`（本地 HTTP/2 模拟云端）、`internal/mcpserver`（回环 + 常时 Bearer + Host + Origin + 5 个工具）、`cmd/mgd`（`folder`/`serve`/`task`/`magpie install`/`doctor`/`probe`/`auth`）。
- 经第二轮 `codex/gpt-6.3-astra`（`high`）快审并修复全部 5 项 P1 + 1 项 P2：`gate` 绑定锁覆盖取消检查到写入与审计、`backup.Restore` 校验单硬链接/规范路径并原子替换、`task.json` 无损 `MoveFileExW` 原子覆盖、`serve.lock` 跨进程单例、`magpie install` 不把 Bearer 放进子进程 `argv`、`config.Update` 跨进程读写锁。

## 已验证
## 本次离线收尾（2026-12-19）

- 沿用 internal/task.Runner 作为后端适配接缝，新增 AI Studio / 官方 Gemini API 兜底设计。
- 完成 magpie uninstall、doctor --bundle、当前用户级 utostart、20 项离线评测、Tag 发布流水线和 browser-oauth 有界瞬断重试。
- go vet、17 个直接排除凭据提取包的 go test -count=1、Windows/Linux 构建、YAML 校验和脱敏扫描均通过。离线评测 20/20，越权写入 0，可恢复率 100%。
- 未执行真实 Google 登录、Tag、Release、推送或发布。$cov、.tmp-google.png 和既有 auth 改动保留在工作区。
- 仓库 `main` 工作区在本次规划更新前干净，已有规划提交。
- 本机官方 Gemini Windows 应用为 1.27.4，含 `GeminiConnector.exe`（`1.8.0.0`）；仅见内部命名管道 `Google.Gemini.AppLauncher`、`Google.Gemini.Connector`，未注册 `gemini*` URL 协议，无公开非接管交接接口（`official-app` 判定 `unsupported`）。
- 本机未安装 `gemini` CLI 命令；仅确认 `%USERPROFILE%\.gemini\oauth_creds.json` 存在（1853 B，2026-11-23，未读内容），`google_accounts.json` 亦存在且不作令牌来源（`gemini-cli` 判定 `unknown`）。
- 本机已安装 `Cockpit Tools 1.6.2`（含 `cockpit-cli-bundled.exe` `1.6.2`），实测 `account platforms` 共 24 个平台，无 `gemini`、`gemini-cli` 或官方 Windows Gemini app，且无令牌导出子命令（`cockpit` 判定 `unsupported`）。
- 本机 `agy.exe` `1.6.0` 默认使用 `antigravity-cli` 目录与 `https://daily-cloudcode-pa.googleapis.com`（CCPA 域），无令牌导出接口（`agy` 判定 `unsupported`）。
- `browser-oauth` 为规划后备路径，仓库不内置 Google OAuth 客户端秘密（判定 `unknown`）。
- 上游 KyongSik-Yoon `4a1375b` 的 `proto`、`auth`、`punctual`、`scotty`、`config` 可在 Windows 编译。前 4 个的测试通过，`config` 有 1 个测试失败（`TestCollectBootstrapFilesIncludesScreenshotHygieneRule`），原因未查。
- `os.Root` 在 Windows 上的拦截范围和缺口，见架构第 6.1 节。
- `%USERPROFILE%\.gemini\oauth_creds.json` 的脱敏布尔核对：`google_accounts.json` 的 `active` 与 2 个 `old` 项均不匹配 `hjbc`；该文件已于 `2026-11-23T13:26:58Z` 过期，仅含 4 个 scope（含 `cloud-platform`，不含 `gemini`/`assistant`/`client_channel`）。
- `%USERPROFILE%\.antigravity_cockpit` 下无非 Antigravity 的 Gemini 凭据文件；Orca 仅管 Antigravity 域账号，且 `hjbc` 因反重力侧封禁已不在 Orca。本机目前无可直接导入的 `hjbc` 桌面/CLI 域凭据。
- 本机环境变量（`MGD_OAUTH*` / `GEMINI_*CLIENT` / `GOOGLE_*CLIENT` / `GEMINI_*TOKEN`）及常用目录（`.gemini`、`Downloads`、`Documents`、`Desktop`、`D:\codex` 深度 2）复查：除已过期的 `%USERPROFILE%\.gemini\oauth_creds.json` 外无其他 `oauth_creds*` 或 `client_secret*` 文件。
- 只读核查 `%USERPROFILE%\.antigravity_cockpit`（未修改原库、未打印任何邮箱或令牌）：`antigravity_accounts.sqlite` 仅存索引（匹配到 6 个已标注反重力封禁的账号）；`accounts/*.json` 全部为 `AES-256-GCM` 加密信封（`kind: antigravity`、`version: 1`），无明文 `access_token`/`refresh_token` 且属 Antigravity 域，无法直接导入 `mgd` 探测 `robinfrontend-pa.googleapis.com`。
- 全局硬规则已更新并同步（快照 `pre-read-rule-20261219`）：本地内容允许按需只读查看用于排查诊断（仍严禁打印/提交/外传原始秘密），未经明确授权不得修改、删除、覆盖、迁移或导出。
- 无凭据真实网络探针实测：`internal/remote` 直连 `https://robinfrontend-pa.googleapis.com/assistant.mobile.robin.RobinService/GetUsageInfo` 通过 TLS/HTTP2/gRPC 握手，收到标准 `status=16`（`UNAUTHENTICATED`），证明 DNS/代理/HTTP2/gRPC 帧编解码与 trailer 错误解析全线通畅。
- 新增 M1-8 `.github/workflows/ci.yml`（Windows `vet`/`test`/`build` + Linux 交叉编译，零密钥依赖）与 M2-3 `internal/gate` 的 `call.ID` 幂等防重放缓存（含回归单测，重连不重复写入）。
- 全局规则已更新并同步（快照 `pre-avoid-neon-20261219`）：默认优先 `gemini-helium`（`high`），除非用户主动点名否则尽量不调用 `gemini-4-neon`；高风险/不确定处交 `codex/gpt-6.3-astra`（`high` + Fast 快审）。
- `go vet ./...`、`go test -count=1 ./...`（11 个有测包全绿，含攻击测试集、BOM/CRLF 往返、备份失败禁覆盖、`Restore` 禁硬链接与禁覆盖新改、重启 `interrupted` 恢复、同目录写锁、NFR-01、mockcloud 端到端全链路、跨进程排他锁）、`go build -o bin\mgd.exe .\cmd\mgd`、Linux 交叉编译 `GOOS=linux go build ./...`、`mgd doctor`、`mgd magpie install` 全部通过；递归扫描 55 个源码/文档文件脱敏命中 `TOTAL_HITS: 0`。

## 未验证

- `%USERPROFILE%\.gemini\oauth_creds.json` 的账号归属与有效性（严禁在未确认归属为 `hjbc` 前导入测试）。
- `gemini-cli` 凭据或用户自备 `browser-oauth` 配置能否用于本项目自有设备注册（`robinfrontend-pa.googleapis.com`）。
- `hjbc` 在 Google 账号与官方 Windows Gemini 应用侧的可用性（已知仅反重力侧封禁，本轮未做真实登录）。
- M0 使用的实际额度类型是否等于 Windows Gemini 应用的任务额度。
- 关闭上游远程命令和网络能力后，文件工具是否仍能正常派发。
- 设备注册、工具流、读写任务和取消的完整 Windows 闭环。
- 上游 `config` 测试失败的原因，以及移植后是否仍与当前协议版本兼容。

## 下一步

1. 补齐任一反重力被封禁/非主力测试账号的合规桌面/CLI 域凭据（或自备 `MGD_OAUTH_CLIENT_ID` 走 `browser-oauth`），用专用空文件夹实测 M0-4 ~ M0-6（`probe usage` → `probe task` → `probe usage`），核验 H1–H8。
2. H1 真机通过后，用真实 `mgd serve` + `mgd magpie install` 提示命令接入 Magpie，并在 Codex/Claude 中做 M3-2/M3-6 长任务与 20 题评测。
3. 本轮已完成本地阶段提交（未执行 `git push`）；后续补验 H1–H8 通过后可按发布门禁推进。

## 约束

- 不提交或复制凭据、令牌、邮箱、设备编号、抓包、Cookie、官方客户端文件。
- 不读取或解密 Chromium Cookie、Electron 私有数据库、Cockpit SQLite 或 Windows Credential Manager 秘密。
- 不把 `google_accounts.json` 当作令牌来源。
- 变更涉及认证、路径、授权或写入时，需要独立复核。
