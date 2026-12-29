package core

import (
	"path/filepath"
	"testing"
	"time"
)

func TestLifetimeHistoryPreservesOldDaysAndFlushes(t *testing.T) {
	dir := t.TempDir()
	st := &Store{rootDir: dir, runtimeDir: dir, logDir: dir, configPath: filepath.Join(dir, "config.json")}
	days := []UsageDay{}
	now := time.Now()
	for i := 0; i < 130; i++ {
		days = addUsageToDay(days, usageDayKey(now.AddDate(0, 0, -i)), 10, 20, 0, 0, 0, 0)
	}
	b := &Backend{store: st, usageDays: days}
	b.recordUsageDeltaLocked(now, 7, 9, 0, 0, 0, 0)
	b.recordUsageDeltaLocked(now.Add(time.Second), 5, 6, 0, 0, 0, 0)
	b.flushUsageLocked(now.Add(2 * time.Second))
	loaded := loadUsageHistory(st.UsageHistoryPath())
	if len(loaded) != 130 {
		t.Fatalf("lost days: %d", len(loaded))
	}
	var total uint64
	for _, day := range loaded {
		total += day.Tx + day.Rx
	}
	if total != 3927 {
		t.Fatalf("wrong lifetime total %d", total)
	}
}
