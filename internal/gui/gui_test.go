package gui

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
)

func TestFormatSpaceSavedBadge(t *testing.T) {
	const mb = 1024 * 1024
	const gb = 1024 * mb

	cases := []struct {
		bytes int64
		want  string
	}{
		{0, "Space saved: 0 MB"},
		{450 * mb, "room for more clips"},
		{4 * gb, "fresh USB stick"},
		{25 * gb, "Indie game"},
		{42 * gb, "AAA game"},
		{300 * gb, "whole new SSD"},
	}
	for _, tc := range cases {
		got := FormatSpaceSavedBadge(tc.bytes)
		if !strings.Contains(got, tc.want) {
			t.Fatalf("FormatSpaceSavedBadge(%d) = %q, want substring %q", tc.bytes, got, tc.want)
		}
	}
}

func TestDeduplicateDirs(t *testing.T) {
	parent := filepath.Join("C:", "Users", "kid", "Videos")
	child := filepath.Join("C:", "Users", "kid", "Videos", "Medal")
	other := filepath.Join("D:", "Clips")

	got := DeduplicateDirs([]string{child, parent, other, parent})
	if len(got) != 2 {
		t.Fatalf("expected 2 deduplicated dirs, got %v", got)
	}
}

func TestTrayIcons(t *testing.T) {
	pngBytes := TrayIconPNG()
	if len(pngBytes) < 8 || !bytes.Equal(pngBytes[:8], []byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n'}) {
		t.Fatalf("invalid PNG header")
	}

	icoBytes := TrayIconICO()
	if len(icoBytes) < 22 || icoBytes[0] != 0 || icoBytes[1] != 0 || icoBytes[2] != 1 || icoBytes[3] != 0 || icoBytes[4] != 1 {
		t.Fatalf("invalid ICO header")
	}
}

func TestPreviewHandlerRejectsInvalidToken(t *testing.T) {
	svc := NewPreviewService()
	defer svc.Cleanup()

	req := httptest.NewRequest(http.MethodGet, "/preview/nonexistent/before.mp4", nil)
	rec := httptest.NewRecorder()
	svc.ServeHTTP(rec, req)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("expected 404, got %d", rec.Code)
	}
}

func TestSetOverwriteTogglesCompressedSkips(t *testing.T) {
	a := NewApp()
	a.files = []FileItem{
		{Path: `C:\clips\a.mp4`, OutputPath: `C:\clips\Compressed\a.mp4`, Status: "skipped", SkipReason: "already_in_compressed"},
		{Path: `C:\clips\b.mp4`, Status: "skipped", SkipReason: "already_processed"},
	}

	afterEnable := a.SetOverwrite(true)
	if afterEnable[0].Status != "queued" || afterEnable[0].SkipReason != "" {
		t.Fatalf("expected already_in_compressed to become queued, got %+v", afterEnable[0])
	}
	if afterEnable[1].Status != "skipped" || afterEnable[1].SkipReason != "already_processed" {
		t.Fatalf("expected already_processed to remain skipped, got %+v", afterEnable[1])
	}

	afterDisable := a.SetOverwrite(false)
	if afterDisable[0].Status != "skipped" || afterDisable[0].SkipReason != "already_in_compressed" {
		t.Fatalf("expected item to revert to already_in_compressed, got %+v", afterDisable[0])
	}
}

func TestParseOBSBasicINI(t *testing.T) {
	ini := `
[SimpleOutput]
FilePath=D:\Recordings\OBS
[AdvOut]
RecFilePath=E:\OBS_Advanced
`
	dirs := ParseOBSBasicINI(ini)
	if len(dirs) != 2 || dirs[0] != `D:\Recordings\OBS` || dirs[1] != `E:\OBS_Advanced` {
		t.Fatalf("unexpected OBS dirs: %v", dirs)
	}
}

func TestDecodeUTF16LE(t *testing.T) {
	// "D:\Clips\ShadowPlay\0" in UTF-16LE
	s := `D:\Clips\ShadowPlay`
	b := make([]byte, (len(s)+1)*2)
	for i, r := range s {
		b[i*2] = byte(r)
		b[i*2+1] = 0
	}
	got := DecodeUTF16LE(b)
	if got != s {
		t.Fatalf("DecodeUTF16LE = %q, want %q", got, s)
	}
}

func TestRemoveFilesAndFormatters(t *testing.T) {
	a := NewApp()
	a.files = []FileItem{
		{Path: `C:\clips\a.mp4`, Name: "a.mp4"},
		{Path: `C:\clips\b.mp4`, Name: "b.mp4"},
		{Path: `C:\clips\c.mp4`, Name: "c.mp4"},
	}

	remaining, err := a.RemoveFiles([]string{`C:\clips\a.mp4`, `C:\clips\c.mp4`})
	if err != nil || len(remaining) != 1 || remaining[0].Name != "b.mp4" {
		t.Fatalf("expected only b.mp4 remaining, got %+v (err=%v)", remaining, err)
	}

	a.running = true
	if _, err := a.RemoveFiles([]string{`C:\clips\b.mp4`}); err == nil {
		t.Fatal("expected error when removing while running")
	}

	if formatDuration(3661) != "1:01:01" || formatDuration(65) != "1:05" {
		t.Fatalf("unexpected formatDuration output")
	}
	if formatBitrate(30_000_000) != "30.00 Mbps" || formatBitrate(192_000) != "192 kbps" {
		t.Fatalf("unexpected formatBitrate output")
	}
}
