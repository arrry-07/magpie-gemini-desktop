package store

import (
	"errors"
	"sync"

	"github.com/arrry-07/magpie-gemini-desktop/internal/auth/material"
)

// ErrNotFound 表示存储中尚无认证材料。
var ErrNotFound = errors.New("未找到已保存的认证材料")

// Store 定义认证材料的加密持久化接口。
type Store interface {
	Load() (*material.Material, error)
	Save(m *material.Material) error
	Delete() error
}

// MemoryStore 用于单元测试和无盘试验的内存存储实现。
type MemoryStore struct {
	mu  sync.Mutex
	val *material.Material
}

func NewMemoryStore() *MemoryStore {
	return &MemoryStore{}
}

func (s *MemoryStore) Load() (*material.Material, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.val == nil {
		return nil, ErrNotFound
	}
	cp := *s.val
	return &cp, nil
}

func (s *MemoryStore) Save(m *material.Material) error {
	if m == nil {
		return errors.New("认证材料为空")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	cp := *m
	s.val = &cp
	return nil
}

func (s *MemoryStore) Delete() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.val = nil
	return nil
}
