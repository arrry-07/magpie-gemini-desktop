# Project State

| 项 | 内容 |
|---|---|
| 更新时间 | 2026-12-19 |
| 当前阶段 | 总体规划完成，M0 尚未开始 |
| 当前门禁 | 先完成认证来源盘点，再决定是否编写协议验证代码 |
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

## 已验证

- 仓库 `main` 工作区在本次规划更新前干净，已有规划提交。
- 本机官方 Gemini Windows 应用为 1.27.4，包含独立连接器程序。
- 本机日志的脱敏观察显示，官方应用通过本地 IPC 将短期令牌交给连接器，连接器负责设备注册和文件夹工具流。
- 本机存在 Gemini CLI 和 Antigravity 的本地状态，但它们属于不同认证域。
- `jlcodes99/cockpit-tools` 的公开资料覆盖 Gemini CLI、Antigravity 等账号管理，Windows Gemini app 支持仍需单独验证。
- 上游 KyongSik-Yoon `4a1375b` 的 `proto`、`auth`、`punctual`、`scotty`、`config` 可在 Windows 编译。前 4 个的测试通过，`config` 有 1 个测试失败（`TestCollectBootstrapFilesIncludesScreenshotHygieneRule`），原因未查。
- `os.Root` 在 Windows 上的拦截范围和缺口，见架构第 6.1 节。

## 未验证

- 是否存在官方 Gemini Windows 应用允许第三方使用的稳定认证交接。
- Gemini CLI 或 Cockpit 的认证材料能否用于本项目自有设备注册。
- M0 使用的实际额度类型是否等于 Windows Gemini 应用的任务额度。
- 关闭上游远程命令和网络能力后，文件工具是否仍能正常派发。
- 设备注册、工具流、读写任务和取消的完整 Windows 闭环。
- 上游 `config` 测试失败的原因，以及移植后是否仍与当前协议版本兼容。

## 下一步

1. 执行 M0-0，只读盘点官方应用、Gemini CLI、Cockpit 和 `agy` 的可用接口。
2. 仅在 M0-0 得到可行来源后，开始 M0-1 的 Go 协议最小编译。
3. 任何真实登录、令牌导入或文件写入都只使用 `hjbc` 和专用空文件夹，并在脱敏验证报告中记录。
4. M0 未通过前不创建 M1 文件执行器和 MCP 任务服务代码。

## 约束

- 不提交或复制凭据、令牌、邮箱、设备编号、抓包、Cookie、官方客户端文件。
- 不读取或解密 Chromium Cookie、Electron 私有数据库、Cockpit SQLite 或 Windows Credential Manager 秘密。
- 不把 `google_accounts.json` 当作令牌来源。
- 变更涉及认证、路径、授权或写入时，需要独立复核。
