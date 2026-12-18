package fsx

import (
	"bytes"
	"encoding/binary"
	"errors"
	"strings"
	"unicode/utf16"
	"unicode/utf8"
)

// EncodingInfo 描述文本文件的编码、BOM 和换行符风格。
type EncodingInfo struct {
	Charset string // "utf-8", "utf-16le", "utf-16be"
	HasBOM  bool
	CRLF    bool
}

// DecodeText 解码 UTF-8 / UTF-16LE / UTF-16BE 文本；二进制或非法编码返回错误（FR-24）。
func DecodeText(raw []byte) (string, EncodingInfo, error) {
	if len(raw) == 0 {
		return "", EncodingInfo{Charset: "utf-8"}, nil
	}
	var info EncodingInfo
	var text string
	switch {
	case bytes.HasPrefix(raw, []byte{0xEF, 0xBB, 0xBF}):
		body := raw[3:]
		if !utf8.Valid(body) {
			return "", info, errors.New("文件含 UTF-8 BOM 但内容不是有效 UTF-8")
		}
		info = EncodingInfo{Charset: "utf-8", HasBOM: true}
		text = string(body)
	case bytes.HasPrefix(raw, []byte{0xFF, 0xFE}):
		s, err := decodeUTF16(raw[2:], binary.LittleEndian)
		if err != nil {
			return "", info, err
		}
		info = EncodingInfo{Charset: "utf-16le", HasBOM: true}
		text = s
	case bytes.HasPrefix(raw, []byte{0xFE, 0xFF}):
		s, err := decodeUTF16(raw[2:], binary.BigEndian)
		if err != nil {
			return "", info, err
		}
		info = EncodingInfo{Charset: "utf-16be", HasBOM: true}
		text = s
	default:
		if bytes.IndexByte(raw, 0) >= 0 {
			return "", info, errors.New("检测到二进制文件（含 NUL 字节），拒绝编辑")
		}
		if !utf8.Valid(raw) {
			return "", info, errors.New("文件不是有效 UTF-8/UTF-16 编码，拒绝编辑")
		}
		info = EncodingInfo{Charset: "utf-8", HasBOM: false}
		text = string(raw)
	}
	info.CRLF = detectCRLF(text)
	return text, info, nil
}

// EncodeText 按原编码、BOM 与换行符风格将字符串编码回字节（FR-24）。
func EncodeText(text string, info EncodingInfo) []byte {
	normalized := applyLineEnding(text, info.CRLF)
	switch info.Charset {
	case "utf-16le":
		out := make([]byte, 0, len(normalized)*2+2)
		if info.HasBOM {
			out = append(out, 0xFF, 0xFE)
		}
		for _, u := range utf16.Encode([]rune(normalized)) {
			out = binary.LittleEndian.AppendUint16(out, u)
		}
		return out
	case "utf-16be":
		out := make([]byte, 0, len(normalized)*2+2)
		if info.HasBOM {
			out = append(out, 0xFE, 0xFF)
		}
		for _, u := range utf16.Encode([]rune(normalized)) {
			out = binary.BigEndian.AppendUint16(out, u)
		}
		return out
	default:
		if info.HasBOM {
			return append([]byte{0xEF, 0xBB, 0xBF}, normalized...)
		}
		return []byte(normalized)
	}
}

func decodeUTF16(b []byte, order binary.ByteOrder) (string, error) {
	if len(b)%2 != 0 {
		return "", errors.New("UTF-16 字节长度为奇数，拒绝编辑")
	}
	u := make([]uint16, len(b)/2)
	for i := range u {
		u[i] = order.Uint16(b[i*2 : i*2+2])
	}
	return string(utf16.Decode(u)), nil
}

func detectCRLF(s string) bool {
	crlf := strings.Count(s, "\r\n")
	lf := strings.Count(s, "\n") - crlf
	return crlf > 0 && crlf >= lf
}

func applyLineEnding(s string, crlf bool) string {
	unified := strings.ReplaceAll(strings.ReplaceAll(s, "\r\n", "\n"), "\r", "\n")
	if crlf {
		return strings.ReplaceAll(unified, "\n", "\r\n")
	}
	return unified
}
