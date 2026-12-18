// Source: KyongSik-Yoon/gemini-desktop-linux @ 4a1375b6b44108307463aed912dcf273b011d1d1
// Original path: internal/robin/chat.go (ProcessQuery minimal streaming path)
// License: MIT (see THIRD_PARTY_NOTICES.md)
// Changes: Minimal M0 ProcessQuery client with configurable ClientType/RemoteDeviceType,
// redacted errors, and Chinese messages.

package remote

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"

	"github.com/arrry-07/magpie-gemini-desktop/internal/proto"
)

// QueryResult 保存一次 ProcessQuery 调用的最终脱敏结果摘要。
type QueryResult struct {
	ConversationID   string `json:"conversation_id,omitempty"`
	RequestID        string `json:"request_id,omitempty"`
	ResponseID       string `json:"response_id,omitempty"`
	ModelAttribution string `json:"model_attribution,omitempty"`
	Text             string `json:"text,omitempty"`
	TreeCompleted    bool   `json:"tree_completed"`
}

// ProcessQuery 发起本地会话任务流（3 帧打包），并在回调中按需接收流式文本块。
func (c *Client) ProcessQuery(ctx context.Context, params proto.ChatQueryParams, onChunk func(proto.ChatStreamChunk)) (*QueryResult, error) {
	token, err := c.getToken(ctx)
	if err != nil {
		return nil, err
	}
	f1, f2, f3 := proto.EncodeProcessQueryFrames(c.buildChatMetadata(), params)
	var payload bytes.Buffer
	payload.Write(FrameGRPC(f1))
	payload.Write(FrameGRPC(f2))
	payload.Write(FrameGRPC(f3))
	reqBytes := payload.Bytes()

	base, err := c.baseURL()
	if err != nil {
		return nil, err
	}
	doPost := func(tok string) (*http.Response, error) {
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, base+PathProcessQuery, bytes.NewReader(reqBytes))
		if err != nil {
			return nil, err
		}
		c.applyHeaders(req, tok)
		return c.h2Client.Do(req)
	}

	resp, err := doPost(token)
	if err != nil {
		return nil, fmt.Errorf("ProcessQuery 连接失败: %w", err)
	}
	if resp.StatusCode == http.StatusUnauthorized && c.opts.Tokens != nil {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
		resp.Body.Close()
		refreshed, rerr := c.opts.Tokens.ForceRefresh(ctx)
		if rerr != nil || refreshed == "" {
			return nil, errors.New("ProcessQuery 认证失败 (HTTP 401)")
		}
		resp, err = doPost(refreshed)
		if err != nil {
			return nil, fmt.Errorf("ProcessQuery 重试连接失败: %w", err)
		}
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		raw, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		return nil, fmt.Errorf("ProcessQuery HTTP %d: %s", resp.StatusCode, sanitizeGRPCMessage(string(raw)))
	}

	res := &QueryResult{ConversationID: params.ConversationID}
	receivedAny := false
	for {
		frame, rerr := ReadGRPCFrame(resp.Body)
		if rerr == io.EOF {
			grpcStatus := resp.Trailer.Get("Grpc-Status")
			if grpcStatus == "" {
				grpcStatus = resp.Header.Get("Grpc-Status")
			}
			grpcMsg := resp.Trailer.Get("Grpc-Message")
			if grpcMsg == "" {
				grpcMsg = resp.Header.Get("Grpc-Message")
			}
			if grpcStatus != "" && grpcStatus != "0" {
				return res, newGRPCStatusError("ProcessQuery gRPC 错误", grpcStatus, grpcMsg)
			}
			if !receivedAny {
				return res, fmt.Errorf("ProcessQuery 未收到响应帧即结束: %w", io.ErrUnexpectedEOF)
			}
			res.TreeCompleted = true
			return res, nil
		}
		if rerr != nil {
			return res, fmt.Errorf("ProcessQuery 读取响应帧失败: %w", rerr)
		}
		receivedAny = true
		chunks, derr := proto.DecodeProcessQueryResponseFrame(frame)
		if derr != nil {
			continue
		}
		for _, ch := range chunks {
			if ch.ConversationID != "" {
				res.ConversationID = ch.ConversationID
			}
			if ch.RequestID != "" {
				res.RequestID = ch.RequestID
			}
			if ch.ResponseID != "" {
				res.ResponseID = ch.ResponseID
			}
			if ch.ModelAttribution != "" {
				res.ModelAttribution = ch.ModelAttribution
			}
			if ch.Text != "" {
				res.Text = ch.Text
			}
			if ch.TreeCompleted {
				res.TreeCompleted = true
			}
			if onChunk != nil {
				onChunk(ch)
			}
		}
	}
}
