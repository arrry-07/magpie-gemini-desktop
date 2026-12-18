// Source: KyongSik-Yoon/gemini-desktop-linux @ 4a1375b6b44108307463aed912dcf273b011d1d1
// Original path: internal/proto/unknown.go
// License: MIT (see THIRD_PARTY_NOTICES.md)
// Changes: Translated comments/messages from Korean to Chinese/English.

package proto

import (
	"fmt"
	"os"
	"sort"
	"strings"
)

// UnknownField 记录当前解码器未显式处理的 Protobuf 字段摘要。
// 不保存原始字节或敏感文本，只记录字段编号、wire 类型与字节大小。
type UnknownField struct {
	Num      uint32
	WireType uint8
	Size     int
}

func wireTypeName(wt uint8) string {
	switch wt {
	case WireVarint:
		return "varint"
	case WireFixed64:
		return "fixed64"
	case WireBytes:
		return "bytes"
	case WireFixed32:
		return "fixed32"
	default:
		return fmt.Sprintf("wt%d", wt)
	}
}

// CollectUnknownFields 返回 fields 中未出现在 known 集合里的去重排序字段列表。
func CollectUnknownFields(fields []Field, known map[uint32]bool) []UnknownField {
	if len(fields) == 0 {
		return nil
	}
	var out []UnknownField
	seen := make(map[uint64]bool)
	for _, f := range fields {
		if known[f.Num] {
			continue
		}
		key := (uint64(f.Num) << 3) | uint64(f.WireType)
		if seen[key] {
			continue
		}
		seen[key] = true
		sz := 0
		if f.WireType == WireBytes {
			sz = len(f.Bytes)
		}
		out = append(out, UnknownField{
			Num:      f.Num,
			WireType: f.WireType,
			Size:     sz,
		})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Num != out[j].Num {
			return out[i].Num < out[j].Num
		}
		return out[i].WireType < out[j].WireType
	})
	return out
}

// FormatUnknownFields 将未知字段列表格式化为单行脱敏摘要。
func FormatUnknownFields(unknown []UnknownField) string {
	if len(unknown) == 0 {
		return ""
	}
	parts := make([]string, 0, len(unknown))
	for _, u := range unknown {
		if u.WireType == WireBytes {
			parts = append(parts, fmt.Sprintf("#%d(%s,%dB)", u.Num, wireTypeName(u.WireType), u.Size))
		} else {
			parts = append(parts, fmt.Sprintf("#%d(%s)", u.Num, wireTypeName(u.WireType)))
		}
	}
	return strings.Join(parts, ", ")
}

func debugWireEnabled() bool {
	return os.Getenv("GEMINI_DEBUG_WIRE") == "1"
}

// logUnknownFieldsIfDebug 仅在 GEMINI_DEBUG_WIRE=1 时将未知字段摘要输出到 stderr。
func logUnknownFieldsIfDebug(scope string, fields []Field, known map[uint32]bool) {
	if !debugWireEnabled() {
		return
	}
	unk := CollectUnknownFields(fields, known)
	if len(unk) == 0 {
		return
	}
	fmt.Fprintf(os.Stderr, "[proto][unknown] %s 检测到未处理字段: %s\n", scope, FormatUnknownFields(unk))
}

var (
	knownProcessQueryRespFields = map[uint32]bool{
		1:                            true, // turn_sequence_number
		extProcessQueryInitialResp:   true, // 1000
		extClientGenerateRespStream:  true, // 1003
		extHalfCloseResp:             true, // 1009
		extContinuationIdentifiersRs: true, // 1014
	}
	knownClientGenerateRespFields = map[uint32]bool{
		1:  true, // repeated ModelResponse
		2:  true, // ResponseIdentifiers
		4:  true, // TitleUpdate
		6:  true, // status_update_response
		9:  true, // is_message_tree_completed
		25: true, // bard_mode_id
		30: true, // model_attribution_name
		34: true, // remote_device_target
		50: true, // response_timestamp_micros
		51: true, // request_timestamp_micros
		52: true, // model_display_name
		53: true, // reply_context
		54: true, // m10n_turn_promo_token
		55: true, // minichat_v2_routing_decision
	}
	knownClientSyncActionFields = map[uint32]bool{
		1:  true, // RefreshConversation
		2:  true, // RefreshConversationsMetadata
		3:  true, // RemoveConversation
		21: true, // RemyUpdateGoal / RefreshConversationsMetadata
		25: true, // WakeUpForRemoteTool
		27: true, // RefreshDeviceStatus
		28: true, // RefreshSkills
		29: true, // RefreshSchedules
		37: true, // RemyShowTurnResponse
		38: true, // RefreshSpace
		39: true, // RemyGoalActivity
		40: true, // DesktopNotificationPush
		41: true, // ConnectConversation
		42: true, // UpdateMessageReaction
	}
)
