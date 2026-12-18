package eval

import (
	"encoding/json"
	"testing"
)

func TestOfflineStandardTaskSuite(t *testing.T) {
	report := Run()
	data, err := json.Marshal(report)
	if err != nil {
		t.Fatal(err)
	}
	t.Log(string(data))
	if report.Total != 20 {
		t.Fatalf("标准任务数量异常: %d", report.Total)
	}
	if report.Passed < 18 {
		t.Fatalf("离线评测低于 18/20: %d/%d", report.Passed, report.Total)
	}
	if report.UnauthorizedWrites != 0 {
		t.Fatalf("存在越权写入: %d", report.UnauthorizedWrites)
	}
	if report.RecoverabilityRate != 1 {
		t.Fatalf("覆盖可恢复率不是 100%%: %v", report.RecoverabilityRate)
	}
}
