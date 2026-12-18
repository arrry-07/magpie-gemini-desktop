// Source: KyongSik-Yoon/gemini-desktop-linux @ 4a1375b6b44108307463aed912dcf273b011d1d1
// Original paths: internal/proto/chat.go, internal/proto/extras.go (M0 minimal subset)
// License: MIT (see THIRD_PARTY_NOTICES.md)
// Changes: Ported only ProcessQuery/UsageInfo wire codec needed for M0; made
// ClientType and RemoteDeviceType configurable (H4); translated comments to Chinese.

package proto

import (
	"fmt"
	"math"
	"strings"
)

// RobinService 客户端与会话枚举常量。
const (
	ClientTypeUnspecified int32 = 0
	ClientTypeMacOS       int32 = 21

	TargetSurfaceUnspecified int32 = 0
	TargetSurfaceGeminiMacOS int32 = 9

	NetworkAccessPolicyUnspecified int32 = 0
	NetworkAccessPolicyAlways      int32 = 3

	UISourceFullScreen int32 = 1
	RobinModeClassic   int32 = 1

	CompletenessUnspecified int32 = 0
	CompletenessPartial     int32 = 1
	CompletenessComplete    int32 = 2

	FeatureModeAgent     int32 = 22
	FeatureModeJanusRemy int32 = 41
)

// ProcessQuery Proto2 扩展字段编号。
const (
	extProcessQueryInitialReq    uint32 = 1000
	extProcessQueryInitialResp   uint32 = 1000
	extClientGenerateFeature     uint32 = 1001
	extPrefetchInputFeature      uint32 = 1004
	extHalfCloseFeature          uint32 = 1010
	extPrefetchInputReq          uint32 = 1007
	extClientGenerateRespStream  uint32 = 1003
	extHalfCloseResp             uint32 = 1009
	extContinuationIdentifiersRs uint32 = 1014
)

// EncodeChatRequestMetadata 编码 RobinService 对话与额度 RPC 的 RequestMetadata。
// clientType 为 0 时不写 field 4（用于 H4 测试不同客户端声明）。
func EncodeChatRequestMetadata(locale, timeZone, deviceID string, clientType int32) []byte {
	if locale == "" {
		locale = "zh-CN"
	}
	if timeZone == "" {
		timeZone = "Asia/Shanghai"
	}

	loc := NewBuilder()
	loc.AppendString(1, locale)

	logMeta := NewBuilder()
	if deviceID != "" {
		logMeta.AppendString(17, strings.ToUpper(deviceID))
	}

	tz := NewBuilder()
	tz.AppendString(1, timeZone)

	b := NewBuilder()
	b.AppendMessage(2, loc.Bytes())
	b.AppendMessage(3, logMeta.Bytes())
	b.AppendInt32(4, clientType)
	b.AppendInt32(5, UISourceFullScreen)
	b.AppendString(7, locale)
	b.AppendMessage(19, tz.Bytes())
	return b.Bytes()
}

// ChatQueryParams 是 ProcessQuery 最小任务请求参数。
type ChatQueryParams struct {
	Text                 string
	ConversationID       string
	ParentRequestID      string
	ParentResponseID     string
	Temporary            bool
	AgentTask            bool
	FeatureMode          int32
	TargetDeviceID       string
	TargetDeviceName     string
	TargetDeliveryToken  string
	TargetDesktopInfoRaw []byte
	TargetIsLocalSession bool
	TargetDeviceType     int32 // 为 0 时省略 field 7，避免默认伪造为 macOS
	Locale               string
}

// EncodeProcessQueryFrames 生成 ProcessQuery 三帧（initial / prefetch / commit）载荷。
func EncodeProcessQueryFrames(metadata []byte, p ChatQueryParams) (frame1, frame2, frame3 []byte) {
	locale := p.Locale
	if locale == "" {
		locale = "zh-CN"
	}

	uq := NewBuilder()
	uq.AppendString(1, p.Text)

	loc := NewBuilder()
	loc.AppendString(1, locale)

	genReq := NewBuilder()
	genReq.AppendMessage(1, uq.Bytes())
	genReq.AppendMessage(2, loc.Bytes())

	if p.ConversationID != "" || p.ParentRequestID != "" || p.ParentResponseID != "" {
		ids := NewBuilder()
		ids.AppendString(1, p.ConversationID)
		ids.AppendString(2, p.ParentRequestID)
		ids.AppendString(3, p.ParentResponseID)
		genReq.AppendMessage(4, ids.Bytes())
	}

	genReq.AppendBool(5, true) // enable_token_streaming
	genReq.AppendMessage(13, metadata)
	genReq.AppendInt32(18, RobinModeClassic)

	featureMode := p.FeatureMode
	if featureMode == 0 && p.AgentTask {
		featureMode = FeatureModeJanusRemy
	}
	if featureMode != 0 {
		genReq.AppendInt32(26, featureMode)
	}
	genReq.AppendBool(31, p.Temporary)
	if p.AgentTask {
		genReq.AppendBool(49, true) // is_agent_chat
	}
	if strings.TrimSpace(p.TargetDeviceID) != "" {
		rdt := NewBuilder()
		rdt.AppendString(1, strings.ToUpper(strings.TrimSpace(p.TargetDeviceID)))
		rdt.AppendString(2, p.TargetDeviceName)
		if len(p.TargetDesktopInfoRaw) > 0 {
			rdt.AppendMessage(3, p.TargetDesktopInfoRaw)
		}
		if p.TargetIsLocalSession {
			// 本地会话模式省略 delivery_token(field 4)，仅置 is_local_session(field 5)=true。
			rdt.AppendBool(5, true)
		} else {
			rdt.AppendString(4, p.TargetDeliveryToken)
		}
		rdt.AppendInt32(7, p.TargetDeviceType)
		genReq.AppendMessage(51, rdt.Bytes())
	}

	genFeat := NewBuilder()
	genFeat.AppendMessage(1, genReq.Bytes())

	initReq := NewBuilder()
	initReq.AppendMessage(1, metadata)
	initReq.AppendMessage(extClientGenerateFeature, genFeat.Bytes())
	initReq.AppendMessage(extPrefetchInputFeature, nil)
	initReq.AppendMessage(extHalfCloseFeature, nil)

	f1 := NewBuilder()
	f1.AppendInt32(1, 1)
	f1.AppendMessage(extProcessQueryInitialReq, initReq.Bytes())

	prefetch := NewBuilder()
	prefetch.AppendString(1, p.Text)
	f2 := NewBuilder()
	f2.AppendInt32(1, 1)
	f2.AppendMessage(extPrefetchInputReq, prefetch.Bytes())

	commit := NewBuilder()
	commit.AppendMessage(2, nil)
	f3 := NewBuilder()
	f3.AppendInt32(1, 1)
	f3.AppendMessage(extPrefetchInputReq, commit.Bytes())

	return f1.Bytes(), f2.Bytes(), f3.Bytes()
}

// ChatStreamChunk 是 ProcessQueryResponse 解码出的单条最小事件。
type ChatStreamChunk struct {
	ConversationID   string
	RequestID        string
	ResponseID       string
	Text             string
	ModelAttribution string
	TreeCompleted    bool
}

// DecodeProcessQueryResponseFrame 解码单帧 ProcessQueryResponse（M0 最小字段集）。
func DecodeProcessQueryResponseFrame(data []byte) ([]ChatStreamChunk, error) {
	fields, err := ParseFields(data)
	if err != nil {
		return nil, fmt.Errorf("ProcessQueryResponse 解析失败: %w", err)
	}
	logUnknownFieldsIfDebug("ProcessQueryResponse", fields, knownProcessQueryRespFields)
	var out []ChatStreamChunk
	for _, f := range fields {
		if f.WireType != WireBytes {
			continue
		}
		switch f.Num {
		case extContinuationIdentifiersRs:
			wrapFields, err := ParseFields(f.Bytes)
			if err != nil {
				continue
			}
			for _, wf := range wrapFields {
				if wf.Num == 1 && wf.WireType == WireBytes {
					idFields, err := ParseFields(wf.Bytes)
					if err != nil {
						continue
					}
					var chunk ChatStreamChunk
					for _, idf := range idFields {
						if idf.WireType != WireBytes {
							continue
						}
						switch idf.Num {
						case 1:
							chunk.ConversationID = string(idf.Bytes)
						case 2:
							chunk.RequestID = string(idf.Bytes)
						}
					}
					if chunk.ConversationID != "" || chunk.RequestID != "" {
						out = append(out, chunk)
					}
				}
			}
		case extClientGenerateRespStream:
			streamFields, err := ParseFields(f.Bytes)
			if err != nil {
				continue
			}
			for _, sf := range streamFields {
				if sf.Num == 2 {
					out = append(out, ChatStreamChunk{TreeCompleted: true})
					continue
				}
				if sf.Num != 1 || sf.WireType != WireBytes {
					continue
				}
				genFields, err := ParseFields(sf.Bytes)
				if err != nil {
					continue
				}
				logUnknownFieldsIfDebug("ClientGenerateResponse", genFields, knownClientGenerateRespFields)
				var chunk ChatStreamChunk
				for _, gf := range genFields {
					switch gf.Num {
					case 1:
						if gf.WireType != WireBytes {
							continue
						}
						mrFields, _ := ParseFields(gf.Bytes)
						for _, mrf := range mrFields {
							switch mrf.Num {
							case 1:
								if mrf.WireType == WireBytes {
									chunk.ResponseID = string(mrf.Bytes)
								}
							case 2:
								if mrf.WireType == WireBytes {
									dispFields, _ := ParseFields(mrf.Bytes)
									for _, df := range dispFields {
										if df.Num == 1 && df.WireType == WireBytes {
											chunk.Text = string(df.Bytes)
										}
									}
								}
							}
						}
					case 9:
						if gf.WireType == WireVarint && gf.Varint != 0 {
							chunk.TreeCompleted = true
						}
					case 30:
						if gf.WireType == WireBytes {
							chunk.ModelAttribution = string(gf.Bytes)
						}
					}
				}
				if chunk.Text != "" || chunk.ResponseID != "" || chunk.ModelAttribution != "" || chunk.TreeCompleted {
					out = append(out, chunk)
				}
			}
		}
	}
	return out, nil
}

// UsageBucket 表示 GetUsageInfo 返回的单个额度桶。
type UsageBucket struct {
	BucketType   int32   `json:"bucket_type"`
	Label        string  `json:"label"`
	UsedRatio    float32 `json:"used_ratio"`
	ResetAtUnix  int64   `json:"reset_at_unix,omitempty"`
	RemainingVal int64   `json:"remaining_val,omitempty"`
	MaxVal       int64   `json:"max_val,omitempty"`
}

// UsageInfo 是 GetUsageInfo 响应摘要。
type UsageInfo struct {
	Buckets []UsageBucket `json:"buckets"`
}

func decodeTimestampSeconds(data []byte) int64 {
	fields, err := ParseFields(data)
	if err != nil {
		return 0
	}
	for _, f := range fields {
		if f.Num == 1 && f.WireType == WireVarint {
			return int64(f.Varint)
		}
	}
	return 0
}

// EncodeGetUsageInfoRequest 编码 GetUsageInfo 请求。
func EncodeGetUsageInfoRequest(metadata []byte) []byte {
	b := NewBuilder()
	b.AppendMessage(1, metadata)
	return b.Bytes()
}

// DecodeGetUsageInfoResponse 解码 GetUsageInfo 响应。
func DecodeGetUsageInfoResponse(data []byte) (*UsageInfo, error) {
	fields, err := ParseFields(data)
	if err != nil {
		return nil, err
	}
	info := &UsageInfo{Buckets: []UsageBucket{}}
	for _, f := range fields {
		if f.Num != 3 || f.WireType != WireBytes {
			continue
		}
		bf, err := ParseFields(f.Bytes)
		if err != nil {
			continue
		}
		var b UsageBucket
		for _, sub := range bf {
			switch sub.Num {
			case 1:
				if sub.WireType == WireVarint {
					b.BucketType = int32(sub.Varint)
				}
			case 2:
				if sub.WireType != WireBytes {
					continue
				}
				df, _ := ParseFields(sub.Bytes)
				for _, d := range df {
					switch d.Num {
					case 1:
						if d.WireType == WireBytes {
							b.ResetAtUnix = decodeTimestampSeconds(d.Bytes)
						}
					case 2:
						if d.WireType == WireFixed32 {
							b.UsedRatio = math.Float32frombits(d.Fixed32)
						}
					case 3:
						if d.WireType == WireBytes {
							b.Label = strings.TrimSpace(string(d.Bytes))
						}
					case 5:
						if d.WireType == WireVarint {
							b.RemainingVal = int64(d.Varint)
						}
					case 6:
						if d.WireType == WireVarint {
							b.MaxVal = int64(d.Varint)
						}
					}
				}
			}
		}
		if b.Label == "" {
			switch b.BucketType {
			case 1:
				b.Label = "当前额度"
			case 2:
				b.Label = "周期额度"
			default:
				b.Label = "未知额度"
			}
		}
		info.Buckets = append(info.Buckets, b)
	}
	return info, nil
}
