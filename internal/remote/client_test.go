package remote

import (
	"context"
	"crypto/tls"
	"net/http"
	"net/http/httptest"
	"testing"

	"golang.org/x/net/http2"

	"github.com/arrry-07/magpie-gemini-desktop/internal/proto"
)

type staticToken string

func (s staticToken) AccessToken(context.Context) (string, error)  { return string(s), nil }
func (s staticToken) ForceRefresh(context.Context) (string, error) { return string(s), nil }

type stubHandler struct {
	gotCalls []ToolCall
}

func (h *stubHandler) Handle(_ context.Context, call ToolCall) ToolResult {
	h.gotCalls = append(h.gotCalls, call)
	return ToolResult{
		ID:       call.ID,
		Name:     call.Name,
		Response: map[string]any{"ok": true, "echo": call.Args["path"]},
	}
}

func newTestHTTP2Client(srv *httptest.Server) *http.Client {
	tr := &http2.Transport{
		TLSClientConfig: &tls.Config{InsecureSkipVerify: true},
	}
	return &http.Client{Transport: tr}
}

func TestRegisterDeviceWireDefaultsAreSafe(t *testing.T) {
	var sawRemoteCmd bool
	var remoteCmdVal uint64
	var sawNetworkPolicy bool
	var networkPolicyVal uint64

	srv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != PathRegister {
			t.Errorf("unexpected path: %s", r.URL.Path)
		}
		frame, err := ReadGRPCFrame(r.Body)
		if err != nil {
			t.Errorf("ReadGRPCFrame: %v", err)
			return
		}
		fields, err := proto.ParseFields(frame)
		if err != nil {
			t.Errorf("ParseFields: %v", err)
			return
		}
		for _, f := range fields {
			if f.Num == 5 { // desktop_device_info
				df, _ := proto.ParseFields(f.Bytes)
				for _, d := range df {
					if d.Num == 8 {
						sawRemoteCmd = true
						remoteCmdVal = d.Varint
					}
					if d.Num == 9 {
						cf, _ := proto.ParseFields(d.Bytes)
						for _, c := range cf {
							if c.Num == 2 {
								sawNetworkPolicy = true
								networkPolicyVal = c.Varint
							}
						}
					}
				}
			}
		}
		reg := proto.NewBuilder()
		reg.AppendInt32(1, 0)
		reg.AppendString(2, "DEV-1")
		resp := proto.NewBuilder()
		resp.AppendMessage(3, reg.Bytes())

		w.Header().Set("Content-Type", "application/grpc")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(FrameGRPC(resp.Bytes()))
	}))
	srv.EnableHTTP2 = true
	srv.StartTLS()
	defer srv.Close()

	c := NewClient(Options{
		Host:       srv.URL,
		DeviceID:   "dev-1",
		DeviceName: "win-test",
		Tokens:     staticToken("tok-test"),
	}, newTestHTTP2Client(srv))

	res, err := c.RegisterDevice(context.Background())
	if err != nil {
		t.Fatalf("RegisterDevice 失败: %v", err)
	}
	if res.DeviceID != "DEV-1" {
		t.Fatalf("DeviceID 不匹配: %+v", res)
	}
	if !sawRemoteCmd || remoteCmdVal != 0 {
		t.Fatalf("enable_remote_command 必须显式为 0, saw=%v val=%d", sawRemoteCmd, remoteCmdVal)
	}
	if !sawNetworkPolicy || networkPolicyVal != 0 {
		t.Fatalf("network_access_policy 必须显式为 0, saw=%v val=%d", sawNetworkPolicy, networkPolicyVal)
	}
}

func TestExecuteRemoteToolsDispatchesToToolHandler(t *testing.T) {
	handler := &stubHandler{}
	var gotToolResult bool

	srv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != PathExecuteTools {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/grpc")
		w.WriteHeader(http.StatusOK)
		flusher, _ := w.(http.Flusher)

		// 1. Read ConnectRequest
		if _, err := ReadGRPCFrame(r.Body); err != nil {
			t.Errorf("read connect frame: %v", err)
			return
		}
		// 2. Send ConnectAck + ToolCall
		ack := proto.NewBuilder()
		ack.AppendBool(1, true)
		ack.AppendString(2, "sess-42")
		ev1 := proto.NewBuilder()
		ev1.AppendMessage(1, ack.Bytes())
		_, _ = w.Write(FrameGRPC(ev1.Bytes()))
		flusher.Flush()

		fc := proto.NewBuilder()
		fc.AppendString(1, "read_file")
		fc.AppendString(2, "call-1")
		fc.AppendMessage(3, proto.EncodeStruct(map[string]any{"path": "test.txt"}))
		args := proto.NewBuilder()
		args.AppendMessage(1, fc.Bytes())
		ev2 := proto.NewBuilder()
		ev2.AppendMessage(2, args.Bytes())
		ev2.AppendString(5, "conv-1")
		ev2.AppendBool(6, true)
		_, _ = w.Write(FrameGRPC(ev2.Bytes()))
		flusher.Flush()

		// 3. Read ToolResult
		resFrame, err := ReadGRPCFrame(r.Body)
		if err != nil {
			t.Errorf("read result frame: %v", err)
			return
		}
		if len(resFrame) > 0 {
			gotToolResult = true
		}
		// 4. Send SessionComplete
		ev3 := proto.NewBuilder()
		ev3.AppendMessage(3, nil)
		_, _ = w.Write(FrameGRPC(ev3.Bytes()))
		flusher.Flush()
	}))
	srv.EnableHTTP2 = true
	srv.StartTLS()
	defer srv.Close()

	c := NewClient(Options{
		Host:     srv.URL,
		DeviceID: "dev-1",
		Handler:  handler,
		Tokens:   staticToken("tok-test"),
	}, newTestHTTP2Client(srv))

	if err := c.RunRemoteToolStream(context.Background(), "rk-1", "rt-1"); err != nil {
		t.Fatalf("RunRemoteToolStream 失败: %v", err)
	}
	if !gotToolResult {
		t.Fatalf("未收到客户端回传的 ToolResult 帧")
	}
	if len(handler.gotCalls) != 1 || handler.gotCalls[0].Name != "read_file" || handler.gotCalls[0].ConversationID != "conv-1" {
		t.Fatalf("ToolHandler 收到的调用异常: %+v", handler.gotCalls)
	}
}

func TestRejectsPlainHTTPBaseURL(t *testing.T) {
	c := NewClient(Options{
		Host:   "http://example.com",
		Tokens: staticToken("tok"),
	}, nil)
	if _, err := c.ListDevices(context.Background()); err == nil {
		t.Fatalf("必须拒绝明文 http:// Host")
	}
}
