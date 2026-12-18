# magpie-gemini-desktop

[English](README.en.md)

让 Orca 里的 Agent 通过 [Magpie](https://usemagpie.ai/) 调用 Gemini 桌面端的任务模式，在 Windows 本机、只在你授权的文件夹里读写文件。

> **当前状态：规划阶段，还没有可用的程序。** 下一步是协议验证（M0），结果决定项目是否继续。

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
| [参与贡献](CONTRIBUTING.md) | 提 issue 和 PR 的方法 |
| [安全](SECURITY.md) | 漏洞如何私下报告 |

## 使用前须知

- 本项目是非官方的社区项目，与 Google 无关。Gemini 是 Google 的商标。
- 它依赖未公开的协议，**可能违反 Google 服务条款，账号有被限制的风险**。不建议使用主账号。
- 仓库不包含，也不接受任何官方程序文件、OAuth 凭据或令牌。
- 本项目不提供规避限额或风控的功能。

## 致谢

协议与连接器的实现思路来自两个 MIT 项目：[KyongSik-Yoon/gemini-desktop-linux](https://github.com/KyongSik-Yoon/gemini-desktop-linux) 和 [xxnuo/gemini-desktop-linux](https://github.com/xxnuo/gemini-desktop-linux)。详见 [第三方代码声明](THIRD_PARTY_NOTICES.md)。

## 许可证

[MIT](LICENSE)
