// Source: KyongSik-Yoon/gemini-desktop-linux @ 4a1375b6b44108307463aed912dcf273b011d1d1
// Original path: internal/robin/client.go (M0 minimal RPC & ExecuteRemoteTools stream)
// License: MIT (see THIRD_PARTY_NOTICES.md)
// Changes: Decoupled completely from tools, mcp, cua, scotty, config via ToolHandler;
// enforced safe defaults (remote command & network policy off); translated messages to Chinese.

package remote

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"

	"golang.org/x/net/http2"

	"github.com/arrry-07/magpie-gemini-desktop/internal/proto"
)

const (
	DefaultHost      = "robinfrontend-pa.googleapis.com"
	PathRegister     = "/assistant.mobile.robin.notify.GeminiNotifyService/RegisterDevice"
	PathUnregister   = "/assistant.mobile.robin.notify.GeminiNotifyService/UnregisterDevice"
	PathListDevices  = "/assistant.mobile.robin.notify.GeminiNotifyService/ListDevices"
	PathExecuteTools = "/assistant.mobile.robin.notify.GeminiNotifyService/ExecuteRemoteTools"
	PathPresence     = "/assistant.mobile.robin.RobinService/ReportClientPresence"
	PathGetUsageInfo = "/assistant.mobile.robin.RobinService/GetUsageInfo"
	PathProcessQuery = "/assistant.mobile.robin.RobinService/ProcessQuery"
)

// Client 是仅依赖 proto 与 ToolHandler 的最小 HTTP/2 gRPC 客户端。
type Client struct {
	opts      Options
	h2Client  *http.Client
	sessionID string
}

// NewClient 创建一个使用 HTTP/2 的远程客户端；h2Client 为 nil 时创建默认 TLS HTTP/2 传输层。
func NewClient(opts Options, h2Client *http.Client) *Client {
	if opts.Host == "" {
		opts.Host = DefaultHost
	}
	if opts.Locale == "" {
		opts.Locale = "zh-CN"
	}
	if opts.TimeZone == "" {
		opts.TimeZone = "Asia/Shanghai"
	}
	if opts.AppVersion == "" {
		opts.AppVersion = "0.1.0"
	}
	if h2Client == nil {
		tr := &http2.Transport{
			TLSClientConfig: &tls.Config{
				ServerName: opts.Host,
				NextProtos: []string{"h2"},
				MinVersion: tls.VersionTLS12,
			},
			DialTLSContext: func(ctx context.Context, network, addr string, cfg *tls.Config) (net.Conn, error) {
				d := &tls.Dialer{
					NetDialer: &net.Dialer{Timeout: 15 * time.Second, KeepAlive: 30 * time.Second},
					Config:    cfg,
				}
				return d.DialContext(ctx, network, addr)
			},
			ReadIdleTimeout: 30 * time.Second,
			PingTimeout:     15 * time.Second,
		}
		h2Client = &http.Client{Transport: tr}
	}
	return &Client{
		opts:      opts,
		h2Client:  h2Client,
		sessionID: newUUID(),
	}
}

func (c *Client) baseURL() (string, error) {
	host := strings.TrimSpace(c.opts.Host)
	if strings.HasPrefix(strings.ToLower(host), "http://") {
		return "", errors.New("禁止明文 HTTP，远程客户端仅允许 HTTPS")
	}
	if strings.HasPrefix(strings.ToLower(host), "https://") {
		return strings.TrimRight(host, "/"), nil
	}
	return "https://" + host, nil
}

func (c *Client) buildMetadata() []byte {
	return proto.EncodeRequestMetadataWithClientType(
		c.opts.Locale,
		c.opts.TimeZone,
		c.opts.AppVersion,
		c.sessionID,
		strings.ToUpper(c.opts.DeviceID),
		c.opts.ClientType,
	)
}

func (c *Client) buildChatMetadata() []byte {
	return proto.EncodeChatRequestMetadata(
		c.opts.Locale,
		c.opts.TimeZone,
		strings.ToUpper(c.opts.DeviceID),
		c.opts.ClientType,
	)
}

func (c *Client) applyHeaders(req *http.Request, token string) {
	req.Header.Set("Content-Type", "application/grpc")
	req.Header.Set("TE", "trailers")
	req.Header.Set("Authorization", "Bearer "+token)
	if c.opts.BundleID != "" {
		req.Header.Set("X-Ios-Bundle-Identifier", c.opts.BundleID)
	}
	req.Header.Set("Accept-Language", c.opts.Locale)
	req.Header.Set("User-Agent", "magpie-gemini-desktop/"+c.opts.AppVersion)
}

func (c *Client) getToken(ctx context.Context) (string, error) {
	if c.opts.Tokens == nil {
		return "", errors.New("未配置 TokenProvider")
	}
	return c.opts.Tokens.AccessToken(ctx)
}

func (c *Client) invokeUnary(ctx context.Context, rpcPath string, payload []byte) ([]byte, error) {
	token, err := c.getToken(ctx)
	if err != nil {
		return nil, err
	}
	body, unauth, err := c.invokeUnaryOnce(ctx, rpcPath, payload, token)
	if err == nil {
		return body, nil
	}
	if unauth && c.opts.Tokens != nil {
		if refreshed, rerr := c.opts.Tokens.ForceRefresh(ctx); rerr == nil && refreshed != "" {
			body, _, err = c.invokeUnaryOnce(ctx, rpcPath, payload, refreshed)
		}
	}
	return body, err
}

func (c *Client) invokeUnaryOnce(ctx context.Context, rpcPath string, payload []byte, token string) ([]byte, bool, error) {
	base, err := c.baseURL()
	if err != nil {
		return nil, false, err
	}
	url := base + rpcPath
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(FrameGRPC(payload)))
	if err != nil {
		return nil, false, err
	}
	c.applyHeaders(req, token)

	resp, err := c.h2Client.Do(req)
	if err != nil {
		return nil, false, fmt.Errorf("gRPC 调用失败 (%s): %w", rpcPath, err)
	}
	defer resp.Body.Close()

	if resp.StatusCode == http.StatusUnauthorized {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
		return nil, true, fmt.Errorf("gRPC 认证失败 (HTTP 401)")
	}
	ct := strings.ToLower(strings.TrimSpace(resp.Header.Get("Content-Type")))
	if resp.StatusCode != http.StatusOK || !strings.HasPrefix(ct, "application/grpc") {
		raw, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		return nil, false, fmt.Errorf("gRPC 调用失败 (%s, HTTP %d): %s", rpcPath, resp.StatusCode, sanitizeGRPCMessage(string(raw)))
	}
	msg, rerr := ReadGRPCFrame(resp.Body)
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
	grpcStatus := resp.Trailer.Get("Grpc-Status")
	if grpcStatus == "" {
		grpcStatus = resp.Header.Get("Grpc-Status")
	}
	grpcMsg := resp.Trailer.Get("Grpc-Message")
	if grpcMsg == "" {
		grpcMsg = resp.Header.Get("Grpc-Message")
	}
	if rerr == nil && (grpcStatus == "" || grpcStatus == "0") {
		return msg, false, nil
	}
	if grpcStatus != "" && grpcStatus != "0" {
		return nil, grpcStatus == "16", newGRPCStatusError("gRPC 错误", grpcStatus, grpcMsg)
	}
	return nil, false, fmt.Errorf("gRPC 响应帧读取失败 (%s): %w", rpcPath, rerr)
}

// RegisterDevice 注册当前设备；默认关闭远程命令和网络访问（硬性规则 #4）。
func (c *Client) RegisterDevice(ctx context.Context) (*proto.RegisterDeviceResult, error) {
	desktopInfo := proto.EncodeDesktopDeviceInfo(proto.DesktopDeviceParams{
		DeviceID:             strings.ToUpper(c.opts.DeviceID),
		DeviceName:           c.opts.DeviceName,
		ToolDeclarations:     c.opts.ToolDeclarations,
		ConnectedFolders:     c.opts.ConnectedFolders,
		EnableRemoteCommand:  c.opts.EnableRemoteCommand,
		FindFoldersConsented: c.opts.FindFoldersConsented,
		NetworkAccessPolicy:  c.opts.NetworkAccessPolicy,
	})
	reqBytes := proto.EncodeRegisterDeviceRequestWithSurface(c.buildMetadata(), c.opts.AppVersion, desktopInfo, c.opts.TargetSurface)
	respBytes, err := c.invokeUnary(ctx, PathRegister, reqBytes)
	if err != nil {
		return nil, err
	}
	return proto.DecodeRegisterDeviceResponse(respBytes)
}

// UnregisterDevice 注销当前设备。
func (c *Client) UnregisterDevice(ctx context.Context) error {
	reqBytes := proto.EncodeUnregisterDeviceRequestWithSurface(c.buildMetadata(), strings.ToUpper(c.opts.DeviceID), c.opts.TargetSurface)
	_, err := c.invokeUnary(ctx, PathUnregister, reqBytes)
	return err
}

// ListDevices 查询当前账号已注册的设备列表。
func (c *Client) ListDevices(ctx context.Context) ([]proto.RegisteredDeviceSummary, error) {
	reqBytes := proto.EncodeListDevicesRequestWithSurface(c.buildMetadata(), c.opts.TargetSurface)
	respBytes, err := c.invokeUnary(ctx, PathListDevices, reqBytes)
	if err != nil {
		return nil, err
	}
	return proto.DecodeListDevicesResponse(respBytes)
}

// ReportClientPresence 上报设备在线状态。
func (c *Client) ReportClientPresence(ctx context.Context) error {
	reqBytes := proto.EncodeReportClientPresenceRequest(c.buildMetadata(), "")
	_, err := c.invokeUnary(ctx, PathPresence, reqBytes)
	return err
}

// GetUsageInfo 查询账号额度桶（用于 M0-6 任务前后对比）。
func (c *Client) GetUsageInfo(ctx context.Context) (*proto.UsageInfo, error) {
	reqBytes := proto.EncodeGetUsageInfoRequest(c.buildChatMetadata())
	respBytes, err := c.invokeUnary(ctx, PathGetUsageInfo, reqBytes)
	if err != nil {
		return nil, err
	}
	return proto.DecodeGetUsageInfoResponse(respBytes)
}

// RunRemoteToolStream 打开双向 ExecuteRemoteTools 流，并将工具调用交给 ToolHandler。
func (c *Client) RunRemoteToolStream(ctx context.Context, sessionRoutingKey, routingToken string) error {
	if c.opts.Handler == nil {
		return errors.New("未配置 ToolHandler")
	}
	token, err := c.getToken(ctx)
	if err != nil {
		return err
	}
	pr, pw := io.Pipe()
	var writeMu sync.Mutex
	var closeOnce sync.Once
	closeWrite := func() {
		closeOnce.Do(func() { _ = pw.Close() })
	}
	sendFrame := func(payload []byte) error {
		writeMu.Lock()
		defer writeMu.Unlock()
		_, werr := pw.Write(FrameGRPC(payload))
		return werr
	}

	base, err := c.baseURL()
	if err != nil {
		closeWrite()
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, base+PathExecuteTools, pr)
	if err != nil {
		closeWrite()
		return err
	}
	c.applyHeaders(req, token)

	errCh := make(chan error, 1)
	go func() {
		connMsg := proto.EncodeRemoteToolConnectRequest(
			c.buildMetadata(),
			sessionRoutingKey,
			strings.ToUpper(c.opts.DeviceID),
			routingToken,
		)
		if werr := sendFrame(connMsg); werr != nil {
			errCh <- fmt.Errorf("发送 RemoteToolConnectRequest 失败: %w", werr)
		}
	}()

	resp, err := c.h2Client.Do(req)
	if err != nil {
		closeWrite()
		return fmt.Errorf("ExecuteRemoteTools 连接失败: %w", err)
	}
	defer resp.Body.Close()
	defer closeWrite()

	if resp.StatusCode == http.StatusUnauthorized {
		return errors.New("ExecuteRemoteTools HTTP 401")
	}
	if resp.StatusCode != http.StatusOK {
		raw, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		return fmt.Errorf("ExecuteRemoteTools HTTP %d: %s", resp.StatusCode, sanitizeGRPCMessage(string(raw)))
	}

	sessionID := sessionRoutingKey
	for {
		select {
		case werr := <-errCh:
			return werr
		default:
		}
		frameBytes, err := ReadGRPCFrame(resp.Body)
		if err == io.EOF {
			grpcStatus := resp.Trailer.Get("Grpc-Status")
			if grpcStatus == "" {
				grpcStatus = resp.Header.Get("Grpc-Status")
			}
			if grpcStatus != "" && grpcStatus != "0" {
				return newGRPCStatusError("ExecuteRemoteTools 流错误", grpcStatus, resp.Trailer.Get("Grpc-Message"))
			}
			return nil
		}
		if err != nil {
			return fmt.Errorf("读取 ExecuteRemoteTools 帧失败: %w", err)
		}
		ev, err := proto.DecodeExecuteRemoteToolsResponse(frameBytes)
		if err != nil {
			continue
		}
		if ev.ConnectAck {
			if !ev.Connected {
				return errors.New("远端拒绝连接工具流")
			}
			if ev.SessionID != "" {
				sessionID = ev.SessionID
			}
		}
		if len(ev.FunctionCalls) > 0 {
			responses := make([]proto.FunctionResponseInput, 0, len(ev.FunctionCalls))
			for _, fc := range ev.FunctionCalls {
				res := c.opts.Handler.Handle(ctx, ToolCall{
					ConversationID:   ev.ConversationID,
					SessionID:        sessionID,
					ID:               fc.ID,
					Name:             fc.Name,
					Args:             fc.Args,
					IsLocalExecution: ev.IsLocalExecution,
				})
				respMap := res.Response
				if respMap == nil {
					respMap = map[string]any{}
				}
				if res.Error != "" {
					respMap["error"] = res.Error
				}
				name := res.Name
				if name == "" {
					name = fc.Name
				}
				id := res.ID
				if id == "" {
					id = fc.ID
				}
				responses = append(responses, proto.FunctionResponseInput{
					Name:     name,
					ID:       id,
					Response: respMap,
				})
			}
			resMsg := proto.EncodeRemoteToolResultRequest(c.buildMetadata(), responses)
			if werr := sendFrame(resMsg); werr != nil {
				return fmt.Errorf("发送工具结果失败: %w", werr)
			}
		}
		if ev.SessionComplete {
			return nil
		}
	}
}

func newUUID() string {
	var b [16]byte
	_, _ = rand.Read(b[:])
	b[6] = (b[6] & 0x0f) | 0x40
	b[8] = (b[8] & 0x3f) | 0x80
	return fmt.Sprintf("%08x-%04x-%04x-%04x-%012x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:16])
}
