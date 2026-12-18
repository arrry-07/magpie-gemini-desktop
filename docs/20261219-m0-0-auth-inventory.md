# M0-0 只读认证来源盘点报告

| 项 | 内容 |
|---|---|
| 阶段 | M0-0（只读盘点，不读取任何秘密凭据） |
| 日期 | 2026-12-19 |
| 基线提交 | `main` @ `d2ed302`（`docs: define auth source plan for M0`） |
| 相关文档 | [认证来源方案](20261219-auth-source-plan.md) · [路线图](20261218-v0.1-roadmap.md) · [架构](20261218-v0.1-architecture.md) · [项目状态](ai-workflow/PROJECT_STATE.md) |
| 合规边界 | 未读取任何令牌、Cookie、授权码、邮箱、设备编号、抓包、官方客户端文件、Electron/Chromium 私有数据库、Cockpit SQLite、Windows Credential Manager 秘密或 `%USERPROFILE%\.gemini\oauth_creds.json` 内容 |

## 1. 结论摘要

- **没有发现可直接零改造成立的首选来源**：`official-app`、`cockpit`、`agy` 均判定为 `unsupported`；`gemini-cli` 与 `browser-oauth` 判定为 `unknown`。
- **未触发硬性停止条件，但进入 M0-1 后仍需先定认证来源路线**：
  - 按路线图，M0-1 仅做离线 Go 模块搭建与 `proto`/`auth` 编译、单测移植，不依赖真实登录或凭据，**可在维护者拍板后有条件启动**。
  - 但在进入 M0-3/M0-4 联网认证试验前，必须由维护者从两条未决候选路径中明确选择：`gemini-cli`（显式导入，需先由用户确认归属为测试小号 `hjbc`）或 `browser-oauth`（需由用户提供 Google public-client 配置）。
  - 若两条候选在后续 M0 验证中均无法兼容 `robinfrontend-pa.googleapis.com` 设备注册与任务额度，则按 `20261219-auth-source-plan.md` 第 5 节停止，绝不回退到 Cookie/私有数据库抓取或接管官方连接器。

## 2. 脱敏能力矩阵

| 来源 | 安装/版本 | 公开接口 | 判定 | 依据/命令摘要 |
|---|---|---|---|---|
| `official-app` | 已安装 `Gemini 1.27.4`（Google LLC）；运行中含 `Gemini`、`GeminiAppLauncher`（`1.0.0.0`）、`GeminiConnector`（`1.8.0.0`）、`GeminiCrashpadHandler`（`1.0.0.0`） | 未发现公开第三方交接接口、CLI 或 `gemini*` URL 协议；仅见内部命名管道 `Google.Gemini.AppLauncher` 与 `Google.Gemini.Connector` | `unsupported` | 【已实测确认】卸载注册表、进程 `FileVersion`、`HKCU`/`HKLM\Software\Classes` 协议名检索及 `\\.\pipe\` 枚举（未连接管道、未读官方文件）。禁止接管官方管道或读取 Electron/Chromium 私有存储，停止深挖 |
| `gemini-cli` | 本机 `PATH` 与常见全局目录均未安装 `gemini` CLI（`npm list -g --depth=0` 亦无匹配）；仅确认 `%USERPROFILE%\.gemini\oauth_creds.json` 存在（1853 B，2026-11-23） | 无已安装 CLI；方案仅规划用户显式指定文件导入。**严禁**把同目录 `google_accounts.json`（存在，122 B，2026-11-23）当作令牌来源 | `unknown` | 【已实测确认】`Get-Command gemini` 未找到，仅对 `%USERPROFILE%\.gemini\` 下文件做 `Test-Path` 与字节数/日期检查，未读内容。【未验证假设】该文件归属账号、是否仍有效及能否用于 `robinfrontend-pa.googleapis.com` 设备注册和桌面端额度均未验证 |
| `cockpit`（`jlcodes99/cockpit-tools`） | 已安装 `Cockpit Tools 1.6.2`（`C:\Program Files\Cockpit Tools\`），随附 `cockpit-cli-bundled.exe`（`cockpit-cli 1.6.2`，未加入 `PATH`） | 有 `--json` CLI（`list` / `switch` / `quota` / `account` / `doctor` / `api-service` / `mcp` / `skill`），但无面向官方 Windows Gemini app 或 Gemini CLI 的平台与令牌导出接口；无匹配 `cockpit` 的命名管道 | `unsupported` | 【已实测确认】`cockpit-cli-bundled.exe --help`、各子命令 `--help`、`account platforms` 仅返回 24 个平台（不含 `gemini`、`gemini-cli` 或桌面端 Gemini），`list`/`switch`/`quota` 仅接受 `[codex, cursor, copilot]`，`skill` 文本检索 `gemini\|export\|token\|logout\|ipc` 零命中。【外部资料提及】方案引用的公开 issue `#3749` 将 Windows Gemini app 列为待补功能 |
| `agy` | 已安装 `%USERPROFILE%\AppData\Local\agy\bin\agy.exe`（`1.6.0`）；`PATH` 另有辅助脚本名 `agy-ban.cmd`、`agy-orca-sync.cmd`（未读内容、未执行） | `login`、`logout`、`usage`、`acp`（无令牌导出接口）；默认数据目录 `antigravity-cli`，默认云端端点 `https://daily-cloudcode-pa.googleapis.com` | `unsupported` | 【已实测确认】`agy --version`、`agy --help`、`agy help login/logout/usage/acp`。其认证域仅属 Antigravity / CCPA，与官方 Windows Gemini 应用的 `robinfrontend-pa.googleapis.com` 域不同，不能作为本项目认证来源 |
| `browser-oauth` | 规划后备路径（不涉及本机软件安装） | 拟采用用户自备 public-client 配置的浏览器 OAuth 回调流程 | `unknown` | 【外部资料提及/方案定位】见 `docs/20261219-auth-source-plan.md` 第 1、3 节。**关键缺口**：仓库不内置 Google OAuth 客户端秘密；用户自备配置、OAuth scope、本地回调、`robinfrontend-pa.googleapis.com` 兼容性和额度类型均未验证 |

> 补充观察：【已实测确认】本机 Appx 存在 `aistudio.google.com-2D87E25A`（`1.0.0.0`），为 AI Studio 网页快捷应用，与官方 Windows Gemini 桌面端连接器无认证交接关系。

## 3. 逐项权限域与退出方式

### 3.1 `official-app`（`unsupported`）

- **已实测确认**：
  - 安装包与进程均位于 `%USERPROFILE%\AppData\Local\Google\Gemini\app-1.27.4\`，版本为 `1.27.4`（`GeminiConnector.exe` 文件版本为 `1.8.0.0`）。
  - 系统存在命名管道 `Google.Gemini.AppLauncher` 与 `Google.Gemini.Connector`（仅做存在性枚举，未打开句柄或通信）。
  - `HKCU:\Software\Classes` 与 `HKLM:\Software\Classes` 中未注册任何 `gemini*` 或 `google.gemini*` URL 协议处理器。
- **外部资料提及**（引自 `docs/20261219-auth-source-plan.md` 与 `docs/20261218-v0.1-architecture.md`）：官方连接器通过本地管道接收短期令牌，向 `robinfrontend-pa.googleapis.com` 注册设备并维持工具流。
- **权限域与退出方式**：属官方 Windows Gemini 桌面端私有域；只能由用户在官方客户端界面内退出登录，无公开第三方撤权或交接接口。
- **停止深挖依据**：在禁止接管连接器进程、禁止读取/解密 Electron/Chromium 私有存储与官方客户端文件的前提下，当前不存在合规的第三方接入入口。

### 3.2 `gemini-cli`（`unknown`）

- **已实测确认**：
  - `gemini` 命令不在 `PATH` 中；常见全局目录（`%APPDATA%\npm`、`%LOCALAPPDATA%\pnpm`、`%USERPROFILE%\.bun\bin`、`%USERPROFILE%\.local\bin`、`%USERPROFILE%\scoop\shims`、Chocolatey、Cloud SDK）均未发现二进制；`npm list -g --depth=0` 无 `gemini` 匹配。
  - `%USERPROFILE%\.gemini\` 目录存在，其中：
    - `oauth_creds.json`：存在（1853 B，修改日期 2026-11-23，**未读内容**）
    - `google_accounts.json`：存在（122 B，修改日期 2026-11-23，**未读内容，严禁当作令牌来源**）
    - `settings.json`：存在（102 B，修改日期 2026-11-23，**未读内容**）
    - `mcp-oauth-tokens.json`：不存在
- **外部资料提及**（引自 `docs/20261219-auth-source-plan.md`）：Gemini CLI 官方文档将账号登录、API key 与 Vertex AI 区分管理，不等同于 Windows Gemini 桌面端会话。
- **权限域与退出方式**：独立于 Windows 桌面端；本机未安装 CLI，无法通过 CLI 命令退出，仅能手动删除本地缓存文件或在 Google 账号安全页撤销授权；未来若接入 `mgd`，`mgd auth logout` 仅清除 `mgd` 自身的 DPAPI 加密副本。
- **未验证风险**：
  1. 未读取文件内容，无法确认该 2026-11-23 的 `oauth_creds.json` 是否属于 M0 测试小号 `hjbc`（如属主力账号则严禁导入测试）。
  2. 即使拿到有效 CLI 凭据，其 scope 能否通过 `robinfrontend-pa.googleapis.com` 设备注册并消耗正确额度类型，完全未验证。
  3. 此前探测过程中 `winget list --name "Gemini"` 因长时间无返回已主动中止，未依赖其结果。

### 3.3 `cockpit`（`unsupported`）

- **已实测确认**：
  - 安装注册表显示 `Cockpit Tools 1.6.2`（Publisher: `jlcodes`），安装位置 `C:\Program Files\Cockpit Tools\`；目录下仅发现 `cockpit-tools.exe`、`cockpit-cli-bundled.exe` 及 `scripts\claude-desktop-auth-helper.cjs`（未读脚本内容）。
  - 存在 `%USERPROFILE%\AppData\Local\cockpit-tools` 与 `%USERPROFILE%\.antigravity_cockpit` 目录（仅查存在性，未读内容、未触碰 SQLite 或密钥文件）。
  - 未发现名称含 `cockpit` 的命名管道。
  - `cockpit-cli-bundled.exe --version` 输出 `cockpit-cli 1.6.2`。
  - `cockpit-cli-bundled.exe account platforms` 实际返回 24 个平台名称：`antigravity`、`antigravity_ide`、`t3code`、`codex`、`claude_manager`、`zed`、`github-copilot`、`windsurf`、`kiro`、`cursor`、`grok`、`codebuddy`、`codebuddy_cn`、`qoder`、`qoder_cn`、`zcode`、`trae`、`trae_solo`、`trae_cn`、`trae_solo_cn`、`workbuddy`、`workbuddy_ai`、`minimaxcode`、`codebuddy_cn_cli`——**无 `gemini`、`gemini-cli` 或任何 Windows Gemini app 项**。
  - `list`/`switch`/`quota` 帮助仅接受 `codex`、`cursor`、`copilot`；全量 `--help` 与 `skill` 过滤检索均无令牌导出子命令或 `gemini`/`ipc` 接口。
  - 为遵守脱敏规则，未执行 `list`、`account list` 或 `doctor`（避免打印邮箱或账号 ID）。
- **外部资料提及**（引自 `docs/20261219-auth-source-plan.md`）：`jlcodes99/cockpit-tools` 公开 issue `#3749` 将“支持 Windows Gemini app”作为待补功能。
- **权限域与退出方式**：属第三方多工具账号编排域，仅在其桌面客户端内管理，无面向本项目的公开交接、导出或撤权接口。

### 3.4 `agy`（`unsupported`）

- **已实测确认**：
  - `%USERPROFILE%\AppData\Local\agy\bin\agy.exe` 存在，`agy --version` 输出 `1.6.0`。
  - `agy --help` 列出认证相关子命令：`login`、`logout`、`usage`（查看额度）与 `acp`（Agent Client Protocol stdio 服务）。
  - `agy help login` 仅提供 `--no-browser` 与 `--status`，`agy help usage` 仅输出额度使用量，无令牌导出能力。
  - `agy help acp` 明确默认参数为 `--app-data-dir antigravity-cli` 与 `--cloud_code_endpoint https://daily-cloudcode-pa.googleapis.com`（CCPA 域）。
- **权限域与退出方式**：仅属 Antigravity / Cloud Code PA 域，与官方 Windows Gemini 应用的 `robinfrontend-pa.googleapis.com` 域隔离；退出命令为 `agy logout`（仅清除 `agy` 自身凭据）。
- **与测试账号约束关系**：已知 `hjbc` 仅在反重力侧被封禁（Google 账号与官方桌面端可用性未在本轮验证），更进一步确认不可走 `agy` 域。

### 3.5 `browser-oauth`（`unknown`）

- **定位与缺口**（引自 `docs/20261219-auth-source-plan.md`）：
  - 本项目不内置 Google OAuth 客户端秘密（client secret）。
  - 若走此路线，需由用户提供合规的 public-client 配置，并单独验证所需 OAuth scope、本机回调流程、`robinfrontend-pa.googleapis.com` 设备注册兼容性及任务额度类型。
- **退出方式（规划）**：通过 `mgd auth logout` 删除本机 DPAPI 加密副本，并由用户在 Google 账号授权管理页面撤销。

## 4. 未验证项与 M0-1 门禁说明

1. 官方 Windows Gemini 应用的 Google 账号 `hjbc` 可用性与额度类型（本轮未做任何登录）。
2. `%USERPROFILE%\.gemini\oauth_creds.json` 的账号归属与有效性（本轮严禁读取内容）。
3. `gemini-cli` 凭据或 `browser-oauth` 凭据能否在关闭上游远程命令和网络访问的情况下完成 `robinfrontend-pa.googleapis.com` 设备注册与工具流。
4. `winget list --name "Gemini"` 在非交互 shell 中超时已中止，不影响 `Get-Command`、常见目录与 `npm list -g` 对 `gemini` CLI 未安装的核验结论。
5. 未测试 `cockpit-cli-bundled.exe doctor` / `list` 运行态输出（因可能暴露邮箱/账号 ID，超出只读脱敏边界）。
6. 外部资料中提及的 `jlcodes99/cockpit-tools` `#3749`、`gemini-cli` 认证文档与 Google 官方说明本轮未联网复核，均按“外部资料提及（引自方案文档）”标注。

## 5. 下一步建议（停在 M0-1 门禁等待拍板）

1. **先确认 M0-1 是否放行**：M0-1 仅建 Go 模块、移植 `proto`/`auth` 并跑 Windows 离线编译与单测，不接触任何真实账号或凭据。
2. **明确 M0-3 的试验来源顺序**（从两条 `unknown` 路径中二选一或排先后）：
   - 选项 A：先准备/确认专用于 `hjbc` 小号的 `gemini-cli` OAuth 登录材料（勿直接复用归属未核实的既有 `oauth_creds.json`），在 M0-3/M0-4 实测协议兼容性。
   - 选项 B：直接推进 `browser-oauth` public-client 配置方案（明确不入库客户端秘密、由用户自备配置）。
3. 确认前不编写 M0-1 及以后的任何 Go 代码。
