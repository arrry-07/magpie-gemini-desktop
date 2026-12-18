package remote

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/arrry-07/magpie-gemini-desktop/internal/proto"
)

func TestProcessQueryThreeFramesAndStreamDecode(t *testing.T) {
	frameCount := 0
	srv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != PathProcessQuery {
			http.NotFound(w, r)
			return
		}
		for {
			_, err := ReadGRPCFrame(r.Body)
			if err != nil {
				break
			}
			frameCount++
		}
		w.Header().Set("Content-Type", "application/grpc")
		w.WriteHeader(http.StatusOK)

		idInner := proto.NewBuilder()
		idInner.AppendString(1, "c_test123")
		idInner.AppendString(2, "r_test456")
		idWrap := proto.NewBuilder()
		idWrap.AppendMessage(1, idInner.Bytes())

		disp := proto.NewBuilder()
		disp.AppendString(1, "done")
		mr := proto.NewBuilder()
		mr.AppendString(1, "rc_1")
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
		_, _ = w.Write(FrameGRPC(resp.Bytes()))
	}))
	srv.EnableHTTP2 = true
	srv.StartTLS()
	defer srv.Close()

	c := NewClient(Options{
		Host:     srv.URL,
		DeviceID: "dev-1",
		Tokens:   staticToken("tok-test"),
	}, newTestHTTP2Client(srv))

	res, err := c.ProcessQuery(context.Background(), proto.ChatQueryParams{
		Text:                 "write test.txt",
		AgentTask:            true,
		TargetDeviceID:       "dev-1",
		TargetIsLocalSession: true,
	}, nil)
	if err != nil {
		t.Fatalf("ProcessQuery 失败: %v", err)
	}
	if frameCount != 3 {
		t.Fatalf("期望收到 3 个 gRPC 请求帧，实际=%d", frameCount)
	}
	if res.ConversationID != "c_test123" || res.Text != "done" || !res.TreeCompleted {
		t.Fatalf("ProcessQuery 结果不匹配: %+v", res)
	}
}
