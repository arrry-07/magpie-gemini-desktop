# AI Studio 兜底设计

## 目的与边界

M0-A5 若无法取得可合规使用的官方桌面端认证材料，项目保留离线文件执行基座，并把云端适配器替换为用户自行配置的官方 Gemini API 或 AI Studio 连接。本文只定义接缝和迁移步骤，不执行真实 API 联调，也不在仓库保存 API key、OAuth 客户端秘密或用户令牌。

离线基座包括 `config`、`fsx`、`gate`、`backup`、`task` 和 `mcpserver`。这些包继续负责授权目录、路径和链接检查、读后写指纹、备份、取消、幂等、审计和本机改动清单。`proto` 不依赖任务，`fsx` 不依赖 Gemini，远程协议也不能绕过 `gate`。

## 适配器接缝

`internal/task` 通过最小 `Runner` 接口接入后端。

```go
type Runner interface {
    RunTask(context.Context, RunRequest) (RunResult, error)
}
```

当前在线实现由 `cmd/mgd` 组装 `remoteRunner`。兜底实现只替换 Runner，收到一轮模型响应中的工具调用后，必须构造 `remote.ToolCall` 并交给同一个 `gate.Gate`。它不得直接调用 `fsx`，不得修改授权配置，也不得把模型声称的改动清单写入任务记录。

## AI Studio / Gemini API 映射

适配器启动时把 `gate.Declarations()` 转成 API 的 function declaration。字段映射如下。

| 本地声明 | API function calling 字段 |
|---|---|
| `Name` | `function_declaration.name` |
| `Description` | `function_declaration.description` |
| `Parameters` | JSON Schema `parameters` |
| `Required` | JSON Schema `required` |

每一轮响应按顺序处理文本和 function call。每个调用都附带本地生成且只在当前任务有效的 `call.ID` 与 conversation binding。调用结果只包含 `gate` 返回的脱敏响应。适配器把结果作为下一轮的 function response，直到模型返回最终文本、任务被取消、超过轮数上限或达到任务超时。多轮上限、单次响应大小和工具结果大小应成为配置常量并在错误中给出稳定错误码。

## 认证、限流和重试

- API key 只从用户显式设置的环境变量或官方 SDK 约定的进程环境读取。不要把 key 放进命令参数、配置 JSON、任务记录或日志。
- 默认不提供内置 key，不自动扫描浏览器 Cookie、官方客户端私有数据库、Credential Manager 或其他私有存储。
- 连接器遇到 `context` 取消时立即停止发送下一轮请求并撤销当前任务绑定。
- 网络连接失败、EOF 和服务端 5xx 只做少量有界重试，使用短退避并尊重取消。4xx、鉴权失败、无效请求和工具参数校验错误直接返回，不重试。
- 429 由适配器读取公开的 Retry-After 上限并夹在本地最大等待时间内，超出上限就返回 `rate_limited`。不得以重试规避配额或风控。

## 退出路径

以下任一情况都结束 Runner，并让 `task.Engine` 生成最终本机清单。

1. 模型返回最终文本。
2. 用户取消或上下文超时。
3. 工具调用被 `gate` 拒绝。
4. API 返回不可重试错误或达到重试次数。
5. 达到多轮、响应大小或总时长上限。

退出时先停止新的 API 请求，再撤销 gate binding。任务状态、备份、审计和 `Changes` 仍沿用现有流程。模型文本可以作为 `Reply` 保存，但不能作为磁盘事实来源。

## 迁移清单

- [ ] 增加一个只依赖 `task`、`gate`、`proto` 和标准库的 API Runner。
- [ ] 增加 API function declaration 和 function response 的序列化单测。
- [ ] 用 httptest 覆盖多轮调用、EOF、5xx、4xx、429、取消和超时。
- [ ] 复用 gate 的拒绝、幂等、指纹冲突、备份失败和取消测试。
- [ ] 增加环境变量读取和日志脱敏检查，确认 key 不进入 argv、stdout、任务 JSON 或诊断包。
- [ ] 在没有真实 Google 账号的环境中只运行 mock/httptest，真实 API 联调另由维护者提供测试凭据并单独记录。
