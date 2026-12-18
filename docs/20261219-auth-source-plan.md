# 认证来源与凭据边界方案

| 项 | 内容 |
|---|---|
| 版本 | v0.1 规划补充 |
| 日期 | 2026-12-19 |
| 状态 | M0 前的架构方案 |
| 相关文档 | [PRD](20261218-v0.1-prd.md) · [架构](20261218-v0.1-architecture.md) · [路线图](20261218-v0.1-roadmap.md) |

## 1. 结论

认证来源要和协议连接器分开。`mgd` 不假定“桌面端已登录”就等于“外部程序可以安全导出令牌”。每种来源都要通过同一个适配接口取得短期认证材料，材料只在内存和本机加密存储中流转。

当前优先级如下：

1. **先验证官方 Windows Gemini 应用的用户授权交接**。只接受官方应用提供的 IPC 或回调交接，不读取 Chromium Cookie，不解密应用数据库，不接管官方连接器。
2. **把 Gemini CLI 凭据作为独立的显式导入来源**。`%USERPROFILE%\\.gemini\\oauth_creds.json` 能证明 CLI 有登录材料，但不能证明它和 Windows 桌面端使用同一种额度或权限。
3. **把 Cockpit 作为可选的账号编排来源**。只使用它公开的 CLI、导出或 IPC 能力，不直接读取 Cockpit 的 SQLite、密钥文件或 Windows Credential Manager 秘密。
4. **保留浏览器 OAuth 作为后备路径**。仓库不内置 Google 客户端秘密，用户提供的客户端配置和权限范围必须单独记录。

如果官方应用没有稳定的用户授权交接，Cockpit 也没有针对官方 Windows Gemini 应用的稳定接口，项目不通过抓 Cookie 或复制内部数据库来“凑通”。此时 M0 应停在认证来源结论上。

## 2. 已核实与未核实

### 2.1 本机只读观察

- 官方 Windows Gemini 应用版本为 `1.27.4`，安装包包含 `GeminiConnector.exe`。
- 官方应用日志显示，应用会刷新访问令牌，将令牌交给连接器的本地 IPC，并执行登录 Cookie 交换。
- 连接器日志显示，它会从应用侧管道收取短期令牌，向 `robinfrontend-pa.googleapis.com` 注册设备，并维护已连接文件夹。
- 应用有独立的 Electron/Chromium 状态目录，包含 Cookie、Local Storage 和应用设置。它们属于敏感认证材料，项目不直接读取。
- 本机存在 Gemini CLI 的 `oauth_creds.json`、账号索引文件和 Antigravity 相关状态。它们属于不同产品的凭据域，不能仅凭文件名合并处理。
- 本机存在 `gemini:antigravity` 这类 Windows Credential Manager 目标名。目标名只能证明存在某类凭据条目，不能证明条目内容、账号归属或官方 Gemini Windows 应用可用。

以上观察没有读取、导出或写入任何凭据值，也不进入仓库。

### 2.2 外部资料

- [Google 的 Windows Gemini 应用说明](https://support.google.com/gemini/answer/18263854)确认官方应用通过浏览器登录，并提供本地桌面入口。
- [Gemini CLI 认证文档](https://github.com/google-gemini/gemini-cli/blob/main/docs/get-started/authentication.mdx)说明登录后的凭据会在本机缓存，并将账号登录、API key、Vertex AI 分成不同方式。
- [jlcodes99/cockpit-tools](https://github.com/jlcodes99/cockpit-tools)是账号管理工具，覆盖 Antigravity、Gemini CLI 等来源。它的公开 issue [#3749](https://github.com/jlcodes99/cockpit-tools/issues/3749)把“支持 Windows Gemini app”作为待补功能，不能当作已完成能力。
- [AGI Cockpit 的账号文档](https://agi-labo.com/en/tools/cockpit/docs/cockpit-cli/reference/accounts)是另一个产品的文档。它明确把 Antigravity 与 Gemini CLI 凭据分开，本项目不把它和 `jlcodes99/cockpit-tools` 混用。

## 3. 来源适配矩阵

| 来源 | 可用材料 | 计划状态 | 禁止做法 | M0 验证 |
|---|---|---|---|---|
| 官方 Windows Gemini 应用 | 用户授权后的应用会话或明确的本地 IPC/回调结果 | 首选候选 | 读 Chromium Cookie、解密应用数据库、注入官方进程、抢占官方连接器 | 能否在不接管官方连接器的情况下取得可注册自有设备的材料 |
| Gemini CLI | 显式指定的 `oauth_creds.json` | 可选导入 | 把 `google_accounts.json` 当令牌，自动扫描所有用户目录，记录文件内容 | 注册设备、额度和桌面任务能力是否一致 |
| Cockpit Tools | 公开 CLI、导出或用户确认的 IPC 结果 | 可选桥接 | 直接读 Cockpit SQLite、密钥文件、Credential Manager 秘密，复制其内部 token | 是否存在稳定的机器可读导出，且来源能用于本项目协议 |
| 浏览器 OAuth | 用户提供的 public-client 配置或项目认可的登录流程 | 后备 | 将客户端秘密提交仓库，在日志中打印授权码或令牌 | 权限范围、回调流程、设备注册和额度类型 |
| Cookie/数据库抓取 | 浏览器 Cookie、Electron 存储、应用私有数据库 | 永不支持 | 解密、导出、注入、绕过官方登录 | 不进入实现和测试路线 |

## 4. 统一接口

认证层拆成三个部分：

```text
auth/source       发现并取得一种来源的认证材料
auth/material     在内存中表示短期令牌、过期时间、来源和权限摘要
auth/store        用 Windows DPAPI 保存 mgd 自己的加密副本
```

来源适配器只返回以下非秘密元数据和内存句柄：

- `source`：`official-app`、`gemini-cli`、`cockpit` 或 `browser-oauth`
- `account_ref`：仅用于选择账号，日志中脱敏
- `expires_at`
- `scope_digest`：权限摘要的不可逆指纹
- `provenance`：用户确认的来源和时间

适配器不得返回或写入明文 token 文件。`remote` 只接收内存中的认证材料，`audit`、`doctor` 和诊断包只记录来源、过期状态和摘要指纹。

## 5. M0 的验证顺序

### M0-0 只读盘点

1. 确认官方应用版本、连接器进程和本地 IPC 端点的存在性。
2. 确认 Cockpit Tools、Gemini CLI 和 `agy` 命令是否安装，读取帮助和版本，不读取秘密。
3. 记录每个来源能提供的接口、权限域和退出方式。
4. 生成脱敏能力矩阵，不保存账号、令牌、Cookie、设备编号或抓包。

完成标准是每个来源都有 `supported`、`unsupported` 或 `unknown` 结论。

### M0-1 至 M0-4 协议最小闭环

沿路线图执行协议编译、认证、设备注册和工具流验证。每次实验只使用 `hjbc` 测试小号和一个空测试文件夹。优先验证官方应用会话来源，再验证 CLI 和 Cockpit 来源。

### M0-5 来源对照

对每个实际可用来源分别记录：

- 能否注册本项目自己的设备
- 能否建立工具流
- 能否让 Gemini 发起列目录、读取和写入
- 实际使用的账号或产品额度类型
- 令牌刷新和注销是否可控

### M0-6 结论门

- **通过**：至少有一个来源能完成设备注册、工具流和 `test.txt` 写入，且不依赖 Cookie/数据库抓取。
- **条件通过**：只能使用显式用户导入，记录安装和安全限制后继续。
- **停止**：唯一可行方案是抓取私有存储、接管官方连接器或无法确认额度来源。

## 6. 对用户的命令规划

命令名先作为规划，不在本轮实现：

```powershell
mgd auth sources
mgd auth login --source official-app
mgd auth import --source gemini-cli --file "$env:USERPROFILE\\.gemini\\oauth_creds.json"
mgd auth import --source cockpit
mgd auth status
mgd auth logout
```

`auth sources` 只做能力发现。`auth import` 必须由用户明确指定来源，不能静默扫描。`official-app` 若没有稳定公开交接，就返回清晰的 `source_unavailable`，引导用户选择浏览器 OAuth 或显式 CLI 导入。

## 7. 决策记录

- **ADR-AUTH-1**：来源适配器与协议层隔离。理由是桌面应用、Gemini CLI 和 Cockpit 的认证域不同，直接复用文件会把账号和额度判断混在一起。
- **ADR-AUTH-2**：不直接读取 Cockpit 数据库或 Windows Credential Manager 秘密。理由是缺少稳定公开接口，且会扩大凭据暴露面。
- **ADR-AUTH-3**：不实现 Cookie/Chromium 数据抓取。理由是依赖加密细节和私有存储，更新即失效，审计和用户撤销边界也不清楚。
- **ADR-AUTH-4**：M0 同时验证“认证材料可用”和“额度类型正确”。能拿到令牌不等于能获得 Windows Gemini 桌面端任务能力。
