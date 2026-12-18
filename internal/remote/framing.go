// Source: KyongSik-Yoon/gemini-desktop-linux @ 4a1375b6b44108307463aed912dcf273b011d1d1
// Original path: internal/robin/client.go (gRPC framing & status sanitization)
// License: MIT (see THIRD_PARTY_NOTICES.md)
// Changes: Extracted framing helpers with zero dependencies on tools/mcp/cua/scotty;
// translated messages to Chinese; redacted debug output.

package remote

import (
	"bytes"
	"compress/flate"
	"compress/gzip"
	"compress/zlib"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net/url"
	"strings"
)

const maxGRPCFrameSize = 64 * 1024 * 1024

// FrameGRPC 在 Protobuf 载荷前添加 5 字节未压缩 gRPC Length-Prefixed-Message 头。
func FrameGRPC(payload []byte) []byte {
	frame := make([]byte, 5+len(payload))
	frame[0] = 0
	binary.BigEndian.PutUint32(frame[1:5], uint32(len(payload)))
	copy(frame[5:], payload)
	return frame
}

func readLimitedDecompressed(r io.Reader) ([]byte, bool, error) {
	decomp, err := io.ReadAll(io.LimitReader(r, maxGRPCFrameSize+1))
	if err != nil {
		return nil, false, err
	}
	if len(decomp) > maxGRPCFrameSize {
		return nil, true, fmt.Errorf("解压后的 gRPC 帧超过最大限制 (%d 字节)", maxGRPCFrameSize)
	}
	return decomp, false, nil
}

// ReadGRPCFrame 读取单个 gRPC 帧；若压缩标志为 1 则按 gzip/zlib/flate 有界解压。
func ReadGRPCFrame(r io.Reader) ([]byte, error) {
	var hdr [5]byte
	if _, err := io.ReadFull(r, hdr[:]); err != nil {
		return nil, err
	}
	length := binary.BigEndian.Uint32(hdr[1:5])
	if length > maxGRPCFrameSize {
		return nil, fmt.Errorf("gRPC 帧长度异常: %d", length)
	}
	buf := make([]byte, length)
	if _, err := io.ReadFull(r, buf); err != nil {
		return nil, err
	}
	if hdr[0] == 0 {
		return buf, nil
	}
	if hdr[0] != 1 {
		return nil, fmt.Errorf("未知的 gRPC 帧标志位: %d", hdr[0])
	}
	if gr, err := gzip.NewReader(bytes.NewReader(buf)); err == nil {
		defer gr.Close()
		if decomp, tooLarge, err := readLimitedDecompressed(gr); err == nil {
			return decomp, nil
		} else if tooLarge {
			return nil, err
		}
	}
	if zr, err := zlib.NewReader(bytes.NewReader(buf)); err == nil {
		defer zr.Close()
		if decomp, tooLarge, err := readLimitedDecompressed(zr); err == nil {
			return decomp, nil
		} else if tooLarge {
			return nil, err
		}
	}
	fr := flate.NewReader(bytes.NewReader(buf))
	defer fr.Close()
	if decomp, tooLarge, err := readLimitedDecompressed(fr); err == nil {
		return decomp, nil
	} else if tooLarge {
		return nil, err
	}
	return nil, fmt.Errorf("解压 gRPC 帧失败 (len=%d)", len(buf))
}

// GRPCStatusError 表示服务端返回的非 0 gRPC 状态码（消息已单行截断脱敏）。
type GRPCStatusError struct {
	Prefix  string
	Status  string
	Message string
}

func (e *GRPCStatusError) Error() string {
	prefix := e.Prefix
	if prefix == "" {
		prefix = "gRPC 错误"
	}
	if e.Message == "" {
		return fmt.Sprintf("%s (status=%s)", prefix, e.Status)
	}
	return fmt.Sprintf("%s (status=%s, msg=%s)", prefix, e.Status, e.Message)
}

func newGRPCStatusError(prefix, status, rawMsg string) *GRPCStatusError {
	decoded := rawMsg
	if unescaped, err := url.PathUnescape(rawMsg); err == nil {
		decoded = unescaped
	}
	return &GRPCStatusError{
		Prefix:  prefix,
		Status:  status,
		Message: sanitizeGRPCMessage(decoded),
	}
}

func IsGRPCUnauthenticated(err error) bool {
	var gerr *GRPCStatusError
	return errors.As(err, &gerr) && gerr.Status == "16"
}

func sanitizeGRPCMessage(decoded string) string {
	s := strings.TrimSpace(strings.ReplaceAll(decoded, "\r\n", "\n"))
	if s == "" {
		return ""
	}
	if idx := strings.IndexByte(s, '\n'); idx >= 0 {
		s = strings.TrimSpace(s[:idx])
	}
	s = strings.Join(strings.Fields(s), " ")
	runes := []rune(s)
	const maxRunes = 220
	if len(runes) > maxRunes {
		s = strings.TrimSpace(string(runes[:maxRunes])) + "…"
	}
	return s
}
