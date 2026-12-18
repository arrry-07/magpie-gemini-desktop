package remote

import (
	"context"

	"github.com/arrry-07/magpie-gemini-desktop/internal/proto"
)

// ToolCall 表示云端通过 ExecuteRemoteTools 下发的一次工具调用。
type ToolCall struct {
	ConversationID   string
	SessionID        string
	ID               string
	Name             string
	Args             map[string]any
	IsLocalExecution bool
}

// ToolResult 表示本地 gate/fsx 返回给云端的工具执行结果。
type ToolResult struct {
	ID       string
	Name     string
	Response map[string]any
	Error    string
}

// ToolHandler 是 remote 与 gate 之间的唯一解耦接口（架构第 4 节）。
// remote 不认识 tools、mcp、cua 或文件系统实现。
type ToolHandler interface {
	Handle(ctx context.Context, call ToolCall) ToolResult
}

// TokenProvider 提供当前可用的短期访问令牌与强制刷新能力。
type TokenProvider interface {
	AccessToken(ctx context.Context) (string, error)
	ForceRefresh(ctx context.Context) (string, error)
}

// Options 配置远程客户端的协议参数与默认安全开关。
type Options struct {
	Host                 string
	DeviceID             string
	DeviceName           string
	Locale               string
	TimeZone             string
	AppVersion           string
	BundleID             string
	ClientType           int32 // 默认 0，H4 验证时可显式指定
	TargetSurface        int32 // 默认 0，H4 验证时可显式指定
	EnableRemoteCommand  bool  // 默认 false（硬性规则 #4）
	FindFoldersConsented bool  // 默认 false
	NetworkAccessPolicy  int32 // 默认 0（硬性规则 #4：关闭网络访问）
	ConnectedFolders     []string
	ToolDeclarations     []proto.FunctionDecl
	Handler              ToolHandler
	Tokens               TokenProvider
}
