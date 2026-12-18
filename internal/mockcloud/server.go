package mockcloud

import (
	"context"
	"crypto/tls"
	"net/http"
	"net/http/httptest"
	"sync"

	"golang.org/x/net/http2"

	"github.com/arrry-07/magpie-gemini-desktop/internal/proto"
	"github.com/arrry-07/magpie-gemini-desktop/internal/remote"
	"github.com/arrry-07/magpie-gemini-desktop/internal/task"
)

// ScriptedCall 定义模拟云端要下发的一次工具调用。
type ScriptedCall struct {
	ConversationID string
	Name           string
	ID             string
	Args           map[string]any
}

// Server 提供无需 Google 账号即可跑通完整流程的本地 HTTP/2 模拟云端（M2-7）。
type Server struct {
	HTTPServer *httptest.Server
	mu         sync.Mutex
	Calls      []ScriptedCall
	Reply      string
	Results    []map[string]any
}

// NewServer 启动启用 TLS + HTTP/2 的模拟 Gemini 服务器。
func NewServer(calls []ScriptedCall, reply string) *Server {
	s := &Server{
		Calls: calls,
		Reply: reply,
	}
	srv := httptest.NewUnstartedServer(http.HandlerFunc(s.handle))
	srv.EnableHTTP2 = true
	srv.StartTLS()
	s.HTTPServer = srv
	return s
}

func (s *Server) Close() {
	if s.HTTPServer != nil {
		s.HTTPServer.Close()
	}
}

func (s *Server) Client(opts remote.Options) *remote.Client {
	opts.Host = s.HTTPServer.URL
	if opts.Tokens == nil {
		opts.Tokens = staticTok("mock-token")
	}
	tr := &http2.Transport{TLSClientConfig: &tls.Config{InsecureSkipVerify: true}}
	return remote.NewClient(opts, &http.Client{Transport: tr})
}

type staticTok string

func (t staticTok) AccessToken(context.Context) (string, error)  { return string(t), nil }
func (t staticTok) ForceRefresh(context.Context) (string, error) { return string(t), nil }

func (s *Server) handle(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/grpc")
	switch r.URL.Path {
	case remote.PathRegister:
		_, _ = remote.ReadGRPCFrame(r.Body)
		reg := proto.NewBuilder()
		reg.AppendInt32(1, 0)
		reg.AppendString(2, "MOCK-DEV-1")
		resp := proto.NewBuilder()
		resp.AppendMessage(3, reg.Bytes())
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(remote.FrameGRPC(resp.Bytes()))

	case remote.PathUnregister:
		_, _ = remote.ReadGRPCFrame(r.Body)
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(remote.FrameGRPC(nil))

	case remote.PathProcessQuery:
		for {
			if _, err := remote.ReadGRPCFrame(r.Body); err != nil {
				break
			}
		}
		w.WriteHeader(http.StatusOK)
		idInner := proto.NewBuilder()
		idInner.AppendString(1, "c_mock_1")
		idInner.AppendString(2, "r_mock_1")
		idWrap := proto.NewBuilder()
		idWrap.AppendMessage(1, idInner.Bytes())

		disp := proto.NewBuilder()
		disp.AppendString(1, s.Reply)
		mr := proto.NewBuilder()
		mr.AppendString(1, "rc_mock_1")
		mr.AppendMessage(2, disp.Bytes())
		gen := proto.NewBuilder()
		gen.AppendMessage(1, mr.Bytes())
		gen.AppendBool(9, true)
		stream := proto.NewBuilder()
		stream.AppendMessage(1, gen.Bytes())
		stream.AppendMessage(2, nil)

		resp := proto.NewBuilder()
		resp.AppendInt32(1, 1)
		resp.AppendMessage(1014, idWrap.Bytes())
		resp.AppendMessage(1003, stream.Bytes())
		_, _ = w.Write(remote.FrameGRPC(resp.Bytes()))

	case remote.PathExecuteTools:
		w.WriteHeader(http.StatusOK)
		flusher, _ := w.(http.Flusher)
		if _, err := remote.ReadGRPCFrame(r.Body); err != nil {
			return
		}
		ack := proto.NewBuilder()
		ack.AppendBool(1, true)
		ack.AppendString(2, "mock-sess-1")
		ev1 := proto.NewBuilder()
		ev1.AppendMessage(1, ack.Bytes())
		_, _ = w.Write(remote.FrameGRPC(ev1.Bytes()))
		flusher.Flush()

		for _, call := range s.Calls {
			convID := call.ConversationID
			if convID == "" {
				convID = "c_mock_1"
			}
			fc := proto.NewBuilder()
			fc.AppendString(1, call.Name)
			fc.AppendString(2, call.ID)
			fc.AppendMessage(3, proto.EncodeStruct(call.Args))
			args := proto.NewBuilder()
			args.AppendMessage(1, fc.Bytes())
			ev := proto.NewBuilder()
			ev.AppendMessage(2, args.Bytes())
			ev.AppendString(5, convID)
			ev.AppendBool(6, true)
			_, _ = w.Write(remote.FrameGRPC(ev.Bytes()))
			flusher.Flush()

			resFrame, err := remote.ReadGRPCFrame(r.Body)
			if err != nil {
				return
			}
			s.mu.Lock()
			s.Results = append(s.Results, map[string]any{"id": call.ID, "bytes": len(resFrame)})
			s.mu.Unlock()
		}
		evEnd := proto.NewBuilder()
		evEnd.AppendMessage(3, nil)
		_, _ = w.Write(remote.FrameGRPC(evEnd.Bytes()))
		flusher.Flush()

	default:
		http.NotFound(w, r)
	}
}

// Runner 将模拟云端适配为 task.Runner。
type Runner struct {
	Server *Server
}

func (r *Runner) RunTask(ctx context.Context, req task.RunRequest) (task.RunResult, error) {
	c := r.Server.Client(remote.Options{
		DeviceID:         "MOCK-DEV-1",
		DeviceName:       "mock-win",
		ConnectedFolders: []string{req.Folder.Path},
		ToolDeclarations: req.Gate.Declarations(),
		Handler:          req.Gate,
	})
	if _, err := c.RegisterDevice(ctx); err != nil {
		return task.RunResult{ErrorCode: "channel_unavailable"}, err
	}
	defer func() {
		_ = c.UnregisterDevice(context.Background())
	}()

	convID := "c_mock_1"
	if req.OnConvID != nil {
		req.OnConvID(convID)
	}
	if err := c.RunRemoteToolStream(ctx, convID, ""); err != nil {
		return task.RunResult{ConversationID: convID, ErrorCode: "channel_unavailable"}, err
	}
	qRes, err := c.ProcessQuery(ctx, proto.ChatQueryParams{
		Text:                 req.Prompt,
		AgentTask:            true,
		TargetDeviceID:       "MOCK-DEV-1",
		TargetIsLocalSession: true,
	}, nil)
	if err != nil {
		return task.RunResult{ConversationID: convID, ErrorCode: "upstream_rejected"}, err
	}
	return task.RunResult{ConversationID: qRes.ConversationID, Reply: qRes.Text}, nil
}
