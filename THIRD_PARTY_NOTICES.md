# 第三方代码声明

本项目移植以下两个 MIT 项目的部分 Go 代码，仅搬用 M0/MVP 所需最小子集并剥离对 `tools`、`mcp`、`cua`、`scotty` 的耦合。

移植时的规则：

1. 每个移植来的文件在开头写明来源仓库、提交和原路径。
2. 在下方"已移植文件"表登记。
3. 保留对应的版权声明和许可证全文。

| 上游 | 基准提交 | 计划用途 |
|---|---|---|
| [KyongSik-Yoon/gemini-desktop-linux](https://github.com/KyongSik-Yoon/gemini-desktop-linux) | `4a1375b6b44108307463aed912dcf273b011d1d1` | 协议编解码、登录、设备注册、对话流、任务桥接 |
| [xxnuo/gemini-desktop-linux](https://github.com/xxnuo/gemini-desktop-linux) | `4591539f700b46d61d317c4bb8febde17e39e621` | 连接器里的文件夹授权、备份、文件读取加固 |

## 已移植文件

| 本仓库路径 | 上游仓库与路径 | 提交 | 改动说明 |
|---|---|---|---|
| `internal/proto/wire.go` | `KyongSik-Yoon/gemini-desktop-linux` `internal/proto/wire.go` | `4a1375b` | 翻译报错并清理韩文注释；默认关闭 `EnableRemoteCommand` 与 `NetworkAccessPolicy`，开放 `ClientType` / `TargetSurface` 供 H3/H4 验证 |
| `internal/proto/unknown.go` | `KyongSik-Yoon/gemini-desktop-linux` `internal/proto/unknown.go` | `4a1375b` | 翻译注释与调试输出为中文 |
| `internal/proto/chat_min.go` | `KyongSik-Yoon/gemini-desktop-linux` `internal/proto/chat.go`、`extras.go`（最小子集） | `4a1375b` | 仅移植 M0 所需的 `ProcessQuery` / `UsageInfo` 编解码；`ClientType` 与 `RemoteDeviceType` 改为可配置 |
| `internal/proto/wire_test.go` | `KyongSik-Yoon/gemini-desktop-linux` `internal/proto/wire_test.go`、`unknown_test.go`、`chat_remote_test.go` | `4a1375b` | 合并 M0 线格式测试并新增安全默认值断言 |
| `internal/auth/source/source.go` | `KyongSik-Yoon/gemini-desktop-linux` `internal/auth/oauth.go`（仅 PKCE/回环流程） | `4a1375b` | 移除 `ExtractCredentialsFromApp` 二进制密钥扫描与明文落盘；改为无内置秘密的显式来源适配与 Windows 浏览器启动 |
| `internal/auth/manager.go` | `KyongSik-Yoon/gemini-desktop-linux` `internal/auth/oauth.go`（singleflight 刷新） | `4a1375b` | 存储改为 `store.Store`（Windows DPAPI），错误信息脱敏 |
| `internal/remote/framing.go` | `KyongSik-Yoon/gemini-desktop-linux` `internal/robin/client.go`（gRPC 帧编解码与错误清洗） | `4a1375b` | 剥离 `tools`/`mcp`/`cua`/`scotty`/`config` 依赖，翻译提示为中文 |
| `internal/remote/client.go` | `KyongSik-Yoon/gemini-desktop-linux` `internal/robin/client.go`（最小 RPC 与工具流） | `4a1375b` | 通过 `ToolHandler` 接口解耦；默认关闭远程命令与网络访问 |
| `internal/remote/chat.go` | `KyongSik-Yoon/gemini-desktop-linux` `internal/robin/chat.go`（`ProcessQuery` 最小流） | `4a1375b` | 仅保留本地会话 3 帧流式调用，报错脱敏并中文化 |

## KyongSik-Yoon/gemini-desktop-linux

```text
MIT License

Copyright (c) 2026 KyongSik Yoon

Permission is hereby granted, free of charge, to any person obtaining a copy
of this software and associated documentation files (the "Software"), to deal
in the Software without restriction, including without limitation the rights
to use, copy, modify, merge, publish, distribute, sublicense, and/or sell
copies of the Software, and to permit persons to whom the Software is
furnished to do so, subject to the following conditions:

The above copyright notice and this permission notice shall be included in all
copies or substantial portions of the Software.

THE SOFTWARE IS PROVIDED "AS IS", WITHOUT WARRANTY OF ANY KIND, EXPRESS OR
IMPLIED, INCLUDING BUT NOT LIMITED TO THE WARRANTIES OF MERCHANTABILITY,
FITNESS FOR A PARTICULAR PURPOSE AND NONINFRINGEMENT. IN NO EVENT SHALL THE
AUTHORS OR COPYRIGHT HOLDERS BE LIABLE FOR ANY CLAIM, DAMAGES OR OTHER
LIABILITY, WHETHER IN AN ACTION OF CONTRACT, TORT OR OTHERWISE, ARISING FROM,
OUT OF OR IN CONNECTION WITH THE SOFTWARE OR THE USE OR OTHER DEALINGS IN THE
SOFTWARE.
```

## xxnuo/gemini-desktop-linux（`gemini-desktop-bin/LICENSE`）

```text
MIT License

Copyright (c) 2026 Gemini Linux integration contributors

Permission is hereby granted, free of charge, to any person obtaining a copy
of this software and associated documentation files (the "Software"), to deal
in the Software without restriction, including without limitation the rights
to use, copy, modify, merge, publish, distribute, sublicense, and/or sell
copies of the Software, and to permit persons to whom the Software is
furnished to do so, subject to the following conditions:

The above copyright notice and this permission notice shall be included in all
copies or substantial portions of the Software.

THE SOFTWARE IS PROVIDED "AS IS", WITHOUT WARRANTY OF ANY KIND, EXPRESS OR
IMPLIED, INCLUDING BUT NOT LIMITED TO THE WARRANTIES OF MERCHANTABILITY,
FITNESS FOR A PARTICULAR PURPOSE AND NONINFRINGEMENT. IN NO EVENT SHALL THE
AUTHORS OR COPYRIGHT HOLDERS BE LIABLE FOR ANY CLAIM, DAMAGES OR OTHER
LIABILITY, WHETHER IN AN ACTION OF CONTRACT, TORT OR OTHERWISE, ARISING FROM,
OUT OF OR IN CONNECTION WITH THE SOFTWARE OR THE USE OR OTHER DEALINGS IN THE
SOFTWARE.
```
