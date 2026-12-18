// Source: KyongSik-Yoon/gemini-desktop-linux @ 4a1375b6b44108307463aed912dcf273b011d1d1
// Original paths: internal/proto/wire_test.go, internal/proto/unknown_test.go, internal/proto/chat_remote_test.go
// License: MIT (see THIRD_PARTY_NOTICES.md)
// Changes: Consolidated M0 wire tests, translated messages to Chinese, added
// safe-default assertions for EnableRemoteCommand, NetworkAccessPolicy, ClientType, TargetSurface.

package proto

import (
	"math"
	"strings"
	"testing"
)

func TestStructRoundTrip(t *testing.T) {
	in := map[string]any{
		"path":      "notes/test.txt",
		"exit_code": 0,
		"success":   true,
		"tags":      []any{"windows", "m0"},
		"nested":    map[string]any{"key": "val"},
	}
	decoded := DecodeStruct(EncodeStruct(in))
	if decoded["path"] != "notes/test.txt" {
		t.Fatalf("path 不匹配: %v", decoded["path"])
	}
	if decoded["exit_code"] != float64(0) {
		t.Fatalf("exit_code 不匹配: %v", decoded["exit_code"])
	}
	if decoded["success"] != true {
		t.Fatalf("success 不匹配: %v", decoded["success"])
	}
}

func TestDesktopDeviceInfoSafeDefaults(t *testing.T) {
	raw := EncodeDesktopDeviceInfo(DesktopDeviceParams{
		DeviceID:   "dev-1",
		DeviceName: "test-win",
	})
	fields, err := ParseFields(raw)
	if err != nil {
		t.Fatalf("ParseFields 失败: %v", err)
	}
	var sawField8, sawField9 bool
	for _, f := range fields {
		switch f.Num {
		case 8:
			sawField8 = true
			if f.Varint != 0 {
				t.Fatalf("默认 enable_remote_command 必须为 false (0), 实际=%d", f.Varint)
			}
		case 9:
			sawField9 = true
			cf, err := ParseFields(f.Bytes)
			if err != nil {
				t.Fatalf("解析 consent 失败: %v", err)
			}
			for _, sub := range cf {
				if sub.Num == 1 && sub.Varint != 0 {
					t.Fatalf("默认 find_folders_consented 必须为 false (0), 实际=%d", sub.Varint)
				}
				if sub.Num == 2 && sub.Varint != 0 {
					t.Fatalf("默认 network_access_policy 必须为 0, 实际=%d", sub.Varint)
				}
			}
		}
	}
	if !sawField8 || !sawField9 {
		t.Fatalf("必须显式编码字段 8 和 9: saw8=%v saw9=%v", sawField8, sawField9)
	}
}

func TestRequestMetadataAndSurfaceDefaults(t *testing.T) {
	meta := EncodeRequestMetadata("zh-CN", "Asia/Shanghai", "0.1.0", "sess-1", "dev-1")
	fields, err := ParseFields(meta)
	if err != nil {
		t.Fatalf("ParseFields(meta) 失败: %v", err)
	}
	for _, f := range fields {
		if f.Num == 4 && f.Varint != 0 {
			t.Fatalf("默认 client_type 不应硬编码为 macOS(21), 实际=%d", f.Varint)
		}
	}

	reg := EncodeRegisterDeviceRequest(meta, "0.1.0", []byte{0x0a, 0x01, 'x'})
	rfields, err := ParseFields(reg)
	if err != nil {
		t.Fatalf("ParseFields(reg) 失败: %v", err)
	}
	for _, f := range rfields {
		if f.Num == 6 && f.Varint != 0 {
			t.Fatalf("默认 target_surface 不应硬编码为 GEMINI_MACOS(9), 实际=%d", f.Varint)
		}
	}
}

func TestExecuteRemoteToolsDecode(t *testing.T) {
	fc := NewBuilder()
	fc.AppendString(1, "write_file")
	fc.AppendString(2, "call_123")
	fc.AppendMessage(3, EncodeStruct(map[string]any{"path": "test.txt"}))

	argsMsg := NewBuilder()
	argsMsg.AppendMessage(1, fc.Bytes())

	resp := NewBuilder()
	resp.AppendMessage(2, argsMsg.Bytes())
	resp.AppendString(5, "conv_999")

	ev, err := DecodeExecuteRemoteToolsResponse(resp.Bytes())
	if err != nil {
		t.Fatalf("解码失败: %v", err)
	}
	if len(ev.FunctionCalls) != 1 || ev.FunctionCalls[0].Name != "write_file" || ev.FunctionCalls[0].ID != "call_123" {
		t.Fatalf("FunctionCall 不匹配: %+v", ev.FunctionCalls)
	}
	if ev.FunctionCalls[0].Args["path"] != "test.txt" {
		t.Fatalf("Args 不匹配: %+v", ev.FunctionCalls[0].Args)
	}
}

func TestProcessQueryLocalSessionOmitsDeliveryToken(t *testing.T) {
	meta := EncodeChatRequestMetadata("zh-CN", "Asia/Shanghai", "dev-1", ClientTypeUnspecified)
	f1, f2, f3 := EncodeProcessQueryFrames(meta, ChatQueryParams{
		Text:                 "create test.txt",
		AgentTask:            true,
		TargetDeviceID:       "dev-1",
		TargetDeviceName:     "win-test",
		TargetDeliveryToken:  "should-be-omitted",
		TargetIsLocalSession: true,
		Locale:               "zh-CN",
	})
	if len(f1) == 0 || len(f2) == 0 || len(f3) == 0 {
		t.Fatalf("ProcessQuery 三帧不应为空")
	}
	if strings.Contains(string(f1), "should-be-omitted") {
		t.Fatalf("本地会话模式不应包含 delivery_token")
	}
}

func TestDecodeUsageInfoAndUnknownFields(t *testing.T) {
	detail := NewBuilder()
	detail.AppendFixed32(2, math.Float32bits(0.42))
	detail.AppendString(3, "test-bucket")
	detail.AppendInt64(5, 58)
	detail.AppendInt64(6, 100)

	bucket := NewBuilder()
	bucket.AppendInt32(1, 1)
	bucket.AppendMessage(2, detail.Bytes())

	resp := NewBuilder()
	resp.AppendMessage(3, bucket.Bytes())

	info, err := DecodeGetUsageInfoResponse(resp.Bytes())
	if err != nil {
		t.Fatalf("DecodeGetUsageInfoResponse 失败: %v", err)
	}
	if len(info.Buckets) != 1 || info.Buckets[0].Label != "test-bucket" || info.Buckets[0].RemainingVal != 58 {
		t.Fatalf("UsageInfo 不匹配: %+v", info)
	}

	b := NewBuilder()
	b.AppendInt32(1, 1)
	b.AppendString(1099, "future")
	fields, err := ParseFields(b.Bytes())
	if err != nil {
		t.Fatalf("ParseFields 失败: %v", err)
	}
	unk := CollectUnknownFields(fields, knownProcessQueryRespFields)
	if len(unk) != 1 || FormatUnknownFields(unk) != "#1099(bytes,6B)" {
		t.Fatalf("未知字段摘要异常: %+v", unk)
	}
}
