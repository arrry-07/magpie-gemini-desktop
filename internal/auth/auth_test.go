package auth

import (
	"context"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/arrry-07/magpie-gemini-desktop/internal/auth/material"
	"github.com/arrry-07/magpie-gemini-desktop/internal/auth/store"
)

func TestMaterialStringRedactsTokens(t *testing.T) {
	m := &material.Material{
		Source:       material.SourceGeminiCLI,
		AccountRef:   "test-ref",
		AccessToken:  "SECRET_ACCESS_TOKEN_12345",
		RefreshToken: "SECRET_REFRESH_TOKEN_67890",
		Scope:        "b a",
		Expiry:       time.Now().Add(time.Hour),
	}
	s := m.String()
	if strings.Contains(s, "SECRET_ACCESS_TOKEN") || strings.Contains(s, "SECRET_REFRESH_TOKEN") {
		t.Fatalf("Material.String 泄露令牌: %s", s)
	}
	if material.ScopeDigest("a b") != material.ScopeDigest("b a") {
		t.Fatalf("ScopeDigest 应对空格分隔的权限顺序无关")
	}
}

func TestManagerSingleflightRefreshAndLogout(t *testing.T) {
	st := store.NewMemoryStore()
	var calls atomic.Int32
	mgr := NewManager(st, func(ctx context.Context, prev *material.Material) (*material.Material, error) {
		calls.Add(1)
		time.Sleep(40 * time.Millisecond)
		return &material.Material{
			Source:       prev.Source,
			AccessToken:  "refreshed-tok",
			RefreshToken: prev.RefreshToken,
			Expiry:       time.Now().Add(time.Hour),
		}, nil
	})
	if err := mgr.Save(&material.Material{
		Source:       material.SourceBrowserOAuth,
		AccessToken:  "expired-tok",
		RefreshToken: "refresh-tok",
		Expiry:       time.Now().Add(-time.Minute),
	}); err != nil {
		t.Fatalf("Save 失败: %v", err)
	}

	var wg sync.WaitGroup
	results := make([]string, 6)
	errs := make([]error, 6)
	for i := 0; i < 6; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			results[idx], errs[idx] = mgr.AccessToken(context.Background())
		}(i)
	}
	wg.Wait()

	if calls.Load() != 1 {
		t.Fatalf("期望 singleflight 只刷新 1 次，实际=%d", calls.Load())
	}
	for i := range results {
		if errs[i] != nil || results[i] != "refreshed-tok" {
			t.Fatalf("goroutine %d 结果异常: tok=%q err=%v", i, results[i], errs[i])
		}
	}
	if err := mgr.Logout(); err != nil {
		t.Fatalf("Logout 失败: %v", err)
	}
	if _, err := mgr.Metadata(); err == nil {
		t.Fatalf("Logout 后 Metadata 应返回错误")
	}
}

func TestLogoutPreventsInFlightRefreshFromWritingBack(t *testing.T) {
	st := store.NewMemoryStore()
	started := make(chan struct{})
	release := make(chan struct{})
	mgr := NewManager(st, func(ctx context.Context, prev *material.Material) (*material.Material, error) {
		close(started)
		<-release
		return &material.Material{
			Source:       prev.Source,
			AccessToken:  "stale-refreshed-tok",
			RefreshToken: prev.RefreshToken,
			Expiry:       time.Now().Add(time.Hour),
		}, nil
	})
	if err := mgr.Save(&material.Material{
		Source:       material.SourceBrowserOAuth,
		AccessToken:  "expired-tok",
		RefreshToken: "refresh-tok",
		Expiry:       time.Now().Add(-time.Minute),
	}); err != nil {
		t.Fatal(err)
	}

	errCh := make(chan error, 1)
	go func() {
		_, err := mgr.AccessToken(context.Background())
		errCh <- err
	}()
	<-started
	if err := mgr.Logout(); err != nil {
		t.Fatalf("Logout 失败: %v", err)
	}
	close(release)
	if err := <-errCh; err == nil {
		t.Fatalf("Logout 后进行中的刷新应返回错误且不得回写")
	}
	if _, err := st.Load(); err != store.ErrNotFound {
		t.Fatalf("Logout 后存储应保持为空，实际 err=%v", err)
	}
}
