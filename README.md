# magpie-gemini-desktop

[English](README.en.md)

让 Orca 里的 Agent 通过 [Magpie](https://usemagpie.ai/) 调用 Gemini 桌面端的任务模式，在 Windows 本机、只在你授权的文件夹里读写文件。

> **当前状态：离线 MVP 与 M4 发布前工程已完成，17 个直接排除凭据提取包的测试包通过，真实 Google 登录 / M0-A5 端到端往返仍待维护者使用有效测试凭据补验。**

## 快速上手（离线/本地命令）

```powershell
go build -o bin\mgd.exe .\cmd\mgd

.\bin\mgd.exe auth sources          # 查看认证来源能力（不读秘密）
.\bin\mgd.exe folder add --mode ro D:\work\notes   # 授权文件夹（默认只读；flags 须放在路径前）
.\bin\mgd.exe doctor                # 分层诊断（登录/配置/来源/额度未知）
.\bin\mgd.exe doctor --bundle .\mgd-doctor.zip # 导出自动脱敏的诊断包
.\bin\mgd.exe magpie install        # 打印脱敏的 Magpie MCP 登记模板（不泄露密钥到 argv）
.\bin\mgd.exe magpie uninstall      # 输出对称的 Magpie 卸载指引
.\bin\mgd.exe autostart status      # 查看当前用户级登录自启状态
.\bin\mgd.exe autostart install --print # 预览自启计划，不改 Startup
.\bin\mgd.exe eval                  # 运行 20 个无账号离线标准任务
.\bin\mgd.exe serve                 # 启动仅监听 127.0.0.1 的 MCP 服务
.\bin\mgd.exe task list             # 查看历史任务与真实改动清单
.\bin\mgd.exe task restore <id>     # 安全恢复（校验单硬链接且不覆盖后续新改）
```

> 真实任务需先通过 `mgd auth import --source gemini-cli --file <oauth_creds.json>` 或自备 `MGD_OAUTH_CLIENT_ID` 后执行 `mgd auth login --source browser-oauth`；仓库不内置任何 Google 客户端秘密。

## 它打算怎么工作

```text
Agent（Codex / Claude / …）
      │  MCP
   Magpie
      │  127.0.0.1
   mgd（本项目） ──────► 你授权的文件夹
      │  对话与工具调用
   Gemini 云端
```

1. Agent 交给它一件文件工作。
2. Gemini 在云端思考，需要读写文件时向本机发出请求。
3. `mgd` 检查授权、备份原文件，再执行。
4. Agent 拿到结果和改动清单，清单以本机执行记录为准。

它不是聊天转 API 的代理。需要把 Gemini 当模型用，请看 [magpie-gemini-web](https://github.com/BUKOWSKIREAL/magpie-gemini-web)。

## 文档

| 文档 | 内容 |
|---|---|
| [PRD](docs/20261218-v0.1-prd.md) | 做什么、不做什么、成功标准、风险 |
| [架构](docs/20261218-v0.1-architecture.md) | 模块、流程、安全边界、接口 |
| [路线图](docs/20261218-v0.1-roadmap.md) | 里程碑与迭代任务 |
| [认证来源方案](docs/20261219-auth-source-plan.md) | 官方桌面端、Gemini CLI、Cockpit 的认证边界与 M0 验证 |
| [项目状态](docs/ai-workflow/PROJECT_STATE.md) | 已验证、未验证与下一步 |
| [AI Studio 兜底设计](docs/20261219-ai-studio-fallback-design.md) | 后端 Runner 接缝与官方 API / AI Studio 迁移清单 |
| [参与贡献](CONTRIBUTING.md) | 提 issue 和 PR 的方法 |
| [安全](SECURITY.md) | 漏洞如何私下报告 |

## 使用前须知

- 本项目是非官方的社区项目，与 Google 无关。Gemini 是 Google 的商标。
- 它依赖未公开的协议，**可能违反 Google 服务条款，账号有被限制的风险**。不建议使用主账号。
- 仓库不包含，也不接受任何官方程序文件、OAuth 凭据或令牌。
- 本项目不提供规避限额或风控的功能。
- `doctor --bundle` 只导出运行摘要、认证元数据摘要和任务状态，不包含任务正文、文件内容或完整隐私路径；写盘前会做 fail-closed 脱敏扫描。
- `autostart` 只面向当前用户级别，`--print` 只预览计划。离线评测通过 `go test -count=1 ./...` 接入 CI。

## 致谢

协议与连接器的实现思路来自两个 MIT 项目：[KyongSik-Yoon/gemini-desktop-linux](https://github.com/KyongSik-Yoon/gemini-desktop-linux) 和 [xxnuo/gemini-desktop-linux](https://github.com/xxnuo/gemini-desktop-linux)。详见 [第三方代码声明](THIRD_PARTY_NOTICES.md)。

## 许可证

[MIT](LICENSE)
