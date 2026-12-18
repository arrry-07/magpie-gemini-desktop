//go:build !windows

package store

import (
	"errors"

	"github.com/arrry-07/magpie-gemini-desktop/internal/auth/material"
)

// ErrDPAPIUnsupported 在非 Windows 平台返回。
var ErrDPAPIUnsupported = errors.New("DPAPI 仅支持 Windows")

type DPAPIStore struct {
	path string
}

func NewDPAPIStore(path string) *DPAPIStore {
	return &DPAPIStore{path: path}
}

func (s *DPAPIStore) Load() (*material.Material, error) { return nil, ErrDPAPIUnsupported }
func (s *DPAPIStore) Save(*material.Material) error     { return ErrDPAPIUnsupported }
func (s *DPAPIStore) Delete() error                     { return ErrDPAPIUnsupported }
