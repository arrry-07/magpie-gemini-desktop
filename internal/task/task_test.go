package task

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/arrry-07/magpie-gemini-desktop/internal/config"
	"github.com/arrry-07/magpie-gemini-desktop/internal/gate"
)

type blockingRunner struct {
	started chan struct{}
}

func (r *blockingRunner) RunTask(ctx context.Context, req RunRequest) (RunResult, error) {
	close(r.started)
	<-ctx.Done()
	return RunResult{}, ctx.Err()
}

func TestRestartMarksRunningTaskInterruptedWithoutRerun(t *testing.T) {
	stateDir := t.TempDir()
	workDir := t.TempDir()
	cfg := config.DefaultConfig()
	if _, err := cfg.AddFolder(workDir, "docs", config.ModeReadWrite, stateDir); err != nil {
		t.Fatal(err)
	}
	taskDir := filepath.Join(stateDir, "tasks", "t_old")
	if err := os.MkdirAll(taskDir, 0o700); err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(Record{
		ID:         "t_old",
		Status:     StatusRunning,
		Prompt:     "do something",
		FolderName: "docs",
		FolderPath: workDir,
		Mode:       config.ModeReadWrite,
	})
	if err := os.WriteFile(filepath.Join(taskDir, "task.json"), raw, 0o600); err != nil {
		t.Fatal(err)
	}

	eng, err := NewEngine(stateDir, cfg, gate.New(), nil)
	if err != nil {
		t.Fatal(err)
	}
	rec, err := eng.Get("t_old")
	if err != nil || rec.Status != StatusFailed || rec.Reason != "interrupted" {
		t.Fatalf("重启后 running 任务必须标为 failed/interrupted: rec=%+v err=%v", rec, err)
	}
}

func TestFolderWriteMutexAndCancel(t *testing.T) {
	stateDir := t.TempDir()
	workDir := t.TempDir()
	cfg := config.DefaultConfig()
	if _, err := cfg.AddFolder(workDir, "docs", config.ModeReadWrite, stateDir); err != nil {
		t.Fatal(err)
	}
	runner := &blockingRunner{started: make(chan struct{})}
	eng, err := NewEngine(stateDir, cfg, gate.New(), runner)
	if err != nil {
		t.Fatal(err)
	}
	rec1, err := eng.Start("first", "docs", config.ModeReadWrite, "")
	if err != nil {
		t.Fatal(err)
	}
	<-runner.started

	if _, err := eng.Start("second", "docs", config.ModeReadWrite, ""); err == nil || !strings.Contains(err.Error(), "folder_busy") {
		t.Fatalf("同目录并发写任务应被拒绝: err=%v", err)
	}

	cancelled, err := eng.Cancel(rec1.ID)
	if err != nil || cancelled.Status != StatusCancelled {
		t.Fatalf("取消失败: rec=%+v err=%v", cancelled, err)
	}
	// Ensure wait finishes promptly on terminal task
	start := time.Now()
	w, err := eng.Wait(rec1.ID, 30)
	if err != nil || w.Status != StatusCancelled || time.Since(start) > time.Second {
		t.Fatalf("Wait 终态返回异常: rec=%+v err=%v elapsed=%v", w, err, time.Since(start))
	}
}
