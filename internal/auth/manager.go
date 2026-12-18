// Source: KyongSik-Yoon/gemini-desktop-linux @ 4a1375b6b44108307463aed912dcf273b011d1d1
// Original path: internal/auth/oauth.go (singleflight refresh coordination)
// License: MIT (see THIRD_PARTY_NOTICES.md)
// Changes: Replaced plaintext file storage with store.Store (DPAPI on Windows),
// serialized Save/Logout with generation counter + flight cancellation to prevent
// logout/refresh write-back races, redacted errors, translated comments to Chinese.

package auth

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/arrry-07/magpie-gemini-desktop/internal/auth/material"
	"github.com/arrry-07/magpie-gemini-desktop/internal/auth/source"
	"github.com/arrry-07/magpie-gemini-desktop/internal/auth/store"
)

type refreshFlight struct {
	done   chan struct{}
	cancel context.CancelFunc
	token  string
	err    error
}

// RefreshFunc 定义单次令牌刷新回调，便于在测试中注入假刷新器。
type RefreshFunc func(ctx context.Context, prev *material.Material) (*material.Material, error)

// Manager 管理内存认证材料、加密存储与并发合并（singleflight）刷新。
type Manager struct {
	mu    sync.Mutex
	gen   uint64
	mat   *material.Material
	store store.Store

	refreshMu  sync.Mutex
	refreshing *refreshFlight
	refreshFn  RefreshFunc
}

// NewManager 创建一个使用指定存储的认证管理器。
func NewManager(st store.Store, refreshFn RefreshFunc) *Manager {
	if refreshFn == nil {
		refreshFn = func(ctx context.Context, prev *material.Material) (*material.Material, error) {
			cfg, err := source.LoadOAuthConfigFromEnv()
			if err != nil {
				return nil, err
			}
			return source.RefreshToken(ctx, cfg, prev)
		}
	}
	return &Manager{
		store:     st,
		refreshFn: refreshFn,
	}
}

// Save 串行保存新的认证材料到加密存储，并递增代际号以作废旧的并发刷新结果。
func (m *Manager) Save(mat *material.Material) error {
	if mat == nil {
		return errors.New("认证材料为空")
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.store != nil {
		if err := m.store.Save(mat); err != nil {
			return err
		}
	}
	cp := *mat
	m.mat = &cp
	m.gen++
	return nil
}

// Metadata 返回非秘密元数据（若未登录则返回 store.ErrNotFound）。
func (m *Manager) Metadata() (material.Metadata, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.mat == nil {
		if err := m.loadUnlocked(); err != nil {
			return material.Metadata{}, err
		}
	}
	return m.mat.Metadata(), nil
}

// Logout 递增代际号、取消进行中的刷新并删除加密存储与内存材料，防止刷新并发写回。
func (m *Manager) Logout() error {
	m.mu.Lock()
	m.gen++
	m.mat = nil
	var delErr error
	if m.store != nil {
		delErr = m.store.Delete()
	}
	m.mu.Unlock()

	m.refreshMu.Lock()
	if m.refreshing != nil && m.refreshing.cancel != nil {
		m.refreshing.cancel()
	}
	m.refreshMu.Unlock()
	return delErr
}

// AccessToken 返回有效短期令牌；距过期不足 2 分钟时自动合并刷新。
func (m *Manager) AccessToken(ctx context.Context) (string, error) {
	return m.getAccessToken(ctx, false)
}

// ForceRefresh 在收到 401/UNAUTHENTICATED 时强制触发刷新。
func (m *Manager) ForceRefresh(ctx context.Context) (string, error) {
	return m.getAccessToken(ctx, true)
}

func (m *Manager) loadUnlocked() error {
	if m.store == nil {
		return store.ErrNotFound
	}
	mat, err := m.store.Load()
	if err != nil {
		return err
	}
	m.mat = mat
	return nil
}

func (m *Manager) saveIfGen(expectedGen uint64, mat *material.Material) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.gen != expectedGen {
		return errors.New("认证状态已变更（如已退出或重新登录），放弃写入过期刷新结果")
	}
	if m.store != nil {
		if err := m.store.Save(mat); err != nil {
			return err
		}
	}
	cp := *mat
	m.mat = &cp
	return nil
}

func (m *Manager) getAccessToken(ctx context.Context, force bool) (string, error) {
	m.mu.Lock()
	if m.mat == nil {
		if err := m.loadUnlocked(); err != nil {
			m.mu.Unlock()
			return "", fmt.Errorf("尚未登录或导入认证材料: %w", err)
		}
	}
	if !force && m.mat.AccessToken != "" && (m.mat.Expiry.IsZero() || time.Until(m.mat.Expiry) > 2*time.Minute) {
		tok := m.mat.AccessToken
		m.mu.Unlock()
		return tok, nil
	}
	if m.mat.RefreshToken == "" {
		m.mu.Unlock()
		return "", errors.New("令牌即将过期且缺少 refresh_token，请重新登录或导入")
	}
	prev := *m.mat
	gen := m.gen
	m.mu.Unlock()
	return m.refreshSingleflight(ctx, gen, &prev, force)
}

func (m *Manager) refreshSingleflight(ctx context.Context, expectedGen uint64, prev *material.Material, force bool) (string, error) {
	m.refreshMu.Lock()
	if fl := m.refreshing; fl != nil {
		m.refreshMu.Unlock()
		select {
		case <-fl.done:
			return fl.token, fl.err
		case <-ctx.Done():
			return "", ctx.Err()
		}
	}
	if !force {
		m.mu.Lock()
		if m.gen != expectedGen {
			m.mu.Unlock()
			m.refreshMu.Unlock()
			return "", errors.New("认证状态已变更")
		}
		if m.mat != nil && m.mat.AccessToken != "" && (m.mat.Expiry.IsZero() || time.Until(m.mat.Expiry) > 2*time.Minute) {
			tok := m.mat.AccessToken
			m.mu.Unlock()
			m.refreshMu.Unlock()
			return tok, nil
		}
		if m.mat != nil && m.mat.RefreshToken != "" {
			cp := *m.mat
			prev = &cp
		}
		m.mu.Unlock()
	}

	reqCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 20*time.Second)
	fl := &refreshFlight{
		done:   make(chan struct{}),
		cancel: cancel,
	}
	m.refreshing = fl
	m.refreshMu.Unlock()

	go func() {
		defer func() {
			cancel()
			m.refreshMu.Lock()
			if m.refreshing == fl {
				m.refreshing = nil
			}
			m.refreshMu.Unlock()
			close(fl.done)
		}()
		next, err := m.refreshFn(reqCtx, prev)
		if err != nil {
			fl.err = err
			return
		}
		if err := m.saveIfGen(expectedGen, next); err != nil {
			fl.err = err
			return
		}
		fl.token = next.AccessToken
	}()

	select {
	case <-fl.done:
		return fl.token, fl.err
	case <-ctx.Done():
		return "", ctx.Err()
	}
}
