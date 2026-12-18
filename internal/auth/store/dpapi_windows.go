//go:build windows

package store

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"syscall"
	"unsafe"

	"github.com/arrry-07/magpie-gemini-desktop/internal/auth/material"
)

var (
	modCrypt32             = syscall.NewLazyDLL("crypt32.dll")
	modKernel32            = syscall.NewLazyDLL("kernel32.dll")
	procCryptProtectData   = modCrypt32.NewProc("CryptProtectData")
	procCryptUnprotectData = modCrypt32.NewProc("CryptUnprotectData")
	procLocalFree          = modKernel32.NewProc("LocalFree")
	procMoveFileExW        = modKernel32.NewProc("MoveFileExW")
)

const (
	cryptprotectUIForbidden  = 0x1
	movefileReplaceExisting  = 0x1
	movefileWriteThrough     = 0x8
)

type dataBlob struct {
	cbData uint32
	pbData *byte
}

func bytesToBlob(b []byte) dataBlob {
	if len(b) == 0 {
		return dataBlob{}
	}
	return dataBlob{
		cbData: uint32(len(b)),
		pbData: &b[0],
	}
}

func protectDPAPI(plain []byte) ([]byte, error) {
	if len(plain) == 0 {
		return nil, errors.New("DPAPI 加密输入为空")
	}
	in := bytesToBlob(plain)
	var out dataBlob
	r, _, err := procCryptProtectData.Call(
		uintptr(unsafe.Pointer(&in)),
		0,
		0,
		0,
		0,
		cryptprotectUIForbidden,
		uintptr(unsafe.Pointer(&out)),
	)
	if r == 0 {
		return nil, fmt.Errorf("DPAPI CryptProtectData 失败: %w", err)
	}
	defer procLocalFree.Call(uintptr(unsafe.Pointer(out.pbData)))
	buf := unsafe.Slice(out.pbData, out.cbData)
	cp := make([]byte, len(buf))
	copy(cp, buf)
	return cp, nil
}

func unprotectDPAPI(cipher []byte) ([]byte, error) {
	if len(cipher) == 0 {
		return nil, errors.New("DPAPI 解密输入为空")
	}
	in := bytesToBlob(cipher)
	var out dataBlob
	r, _, err := procCryptUnprotectData.Call(
		uintptr(unsafe.Pointer(&in)),
		0,
		0,
		0,
		0,
		cryptprotectUIForbidden,
		uintptr(unsafe.Pointer(&out)),
	)
	if r == 0 {
		return nil, fmt.Errorf("DPAPI CryptUnprotectData 失败: %w", err)
	}
	defer procLocalFree.Call(uintptr(unsafe.Pointer(out.pbData)))
	buf := unsafe.Slice(out.pbData, out.cbData)
	cp := make([]byte, len(buf))
	copy(cp, buf)
	return cp, nil
}

func replaceFileAtomic(src, dst string) error {
	srcPtr, err := syscall.UTF16PtrFromString(src)
	if err != nil {
		return err
	}
	dstPtr, err := syscall.UTF16PtrFromString(dst)
	if err != nil {
		return err
	}
	r, _, callErr := procMoveFileExW.Call(
		uintptr(unsafe.Pointer(srcPtr)),
		uintptr(unsafe.Pointer(dstPtr)),
		uintptr(movefileReplaceExisting|movefileWriteThrough),
	)
	if r == 0 {
		return fmt.Errorf("原子替换 token.dat 失败: %w", callErr)
	}
	return nil
}

// DPAPIStore 使用当前 Windows 用户密钥（DPAPI）加密保存 token.dat。
type DPAPIStore struct {
	path string
}

// NewDPAPIStore 创建指向指定路径的 DPAPI 存储实例。
func NewDPAPIStore(path string) *DPAPIStore {
	return &DPAPIStore{path: path}
}

func (s *DPAPIStore) Load() (*material.Material, error) {
	cipher, err := os.ReadFile(s.path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	plain, err := unprotectDPAPI(cipher)
	if err != nil {
		return nil, err
	}
	defer clear(plain)
	var m material.Material
	if err := json.Unmarshal(plain, &m); err != nil {
		return nil, errors.New("已解密认证材料格式无效")
	}
	if m.AccessToken == "" && m.RefreshToken == "" {
		return nil, errors.New("已解密认证材料为空")
	}
	return &m, nil
}

func (s *DPAPIStore) Save(m *material.Material) error {
	if m == nil {
		return errors.New("认证材料为空")
	}
	dir := filepath.Dir(s.path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	plain, err := json.Marshal(m)
	if err != nil {
		return err
	}
	defer clear(plain)
	cipher, err := protectDPAPI(plain)
	if err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, ".token-*.tmp")
	if err != nil {
		return err
	}
	tmp := f.Name()
	cleanup := func() {
		_ = f.Close()
		_ = os.Remove(tmp)
	}
	if _, err := f.Write(cipher); err != nil {
		cleanup()
		return err
	}
	if err := f.Sync(); err != nil {
		cleanup()
		return err
	}
	if err := f.Close(); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	if err := replaceFileAtomic(tmp, s.path); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return nil
}

func (s *DPAPIStore) Delete() error {
	err := os.Remove(s.path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	return err
}
