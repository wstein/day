//go:build !windows

package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestBriefingDirectorySyncFailureReportsWrittenFile(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("uid 0 can open a directory without read permission")
	}
	for _, c := range []struct{ code, want string }{
		{"de", "Datei wurde geschrieben, Verzeichnis-Sync fehlgeschlagen"},
		{"en", "File was written, directory sync failed"},
	} {
		t.Run(c.code, func(t *testing.T) {
			dir := langWS(t, catalogs[c.code], [5]int{}, "2026-12-21")
			board := filepath.Join(dir, "DAYBOARD.md")
			input := filepath.Join(t.TempDir(), "status.json")
			if err := os.WriteFile(input, []byte(`{"schema_version":2,"command":"status","summary":{},"repos":[]}`), 0644); err != nil {
				t.Fatal(err)
			}
			// Write and search permission permit the atomic replacement; opening the directory for sync fails.
			if err := os.Chmod(dir, 0300); err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() {
				if err := os.Chmod(dir, 0755); err != nil {
					t.Error(err)
				}
			})
			rc, _, stderr := runDayOut(t, t.TempDir(), []string{"DAY_LANG=" + c.code}, "briefing", input, "--dir", dir, "--date", "2026-12-21", "--time", "12:00")
			if rc != 2 || !strings.Contains(stderr, c.want) {
				t.Fatalf("rc=%d stderr=%q; want %q", rc, stderr, c.want)
			}
			if got := readFile(t, board); !strings.Contains(got, catalogs[c.code].w("stw_heading")) {
				t.Fatalf("board not written: %s", got)
			}
		})
	}
}
