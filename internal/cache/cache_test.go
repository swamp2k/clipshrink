package cache

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
)

func TestCacheLifecycle(t *testing.T) {
	dir := t.TempDir()
	videoPath := filepath.Join(dir, "clip.mp4")

	// Create >128 KiB file to exercise head+tail partial hashing
	data := bytes.Repeat([]byte("A"), 200*1024)
	if err := os.WriteFile(videoPath, data, 0o644); err != nil {
		t.Fatal(err)
	}

	store, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}

	opt, _, err := store.IsOptimal(videoPath, "balanced")
	if err != nil || opt {
		t.Fatalf("expected not optimal initially, got opt=%v err=%v", opt, err)
	}

	if err := store.MarkOptimal(videoPath, "balanced"); err != nil {
		t.Fatal(err)
	}
	if err := store.RecordSavings(1024 * 1024); err != nil {
		t.Fatal(err)
	}

	// Re-open from disk to verify persistence
	store2, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	opt, entry, err := store2.IsOptimal(videoPath, "balanced")
	if err != nil || !opt || entry == nil || entry.Status != "optimal" {
		t.Fatalf("expected persisted optimal entry, got opt=%v entry=%+v err=%v", opt, entry, err)
	}
	saved, files := store2.LifetimeStats()
	if saved != 1024*1024 || files != 1 {
		t.Fatalf("unexpected lifetime stats: saved=%d files=%d", saved, files)
	}
	if store2.data.LastRunAt == "" {
		t.Fatalf("expected LastRunAt to be persisted on RecordSavings")
	}

	// Modify file content -> hash changes -> no longer optimal
	data[10] = 'B'
	if err := os.WriteFile(videoPath, data, 0o644); err != nil {
		t.Fatal(err)
	}
	opt, _, err = store2.IsOptimal(videoPath, "balanced")
	if err != nil || opt {
		t.Fatalf("expected modified file not to match cache, got opt=%v err=%v", opt, err)
	}
}
