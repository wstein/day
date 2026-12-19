package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// N9: check reports an stw block in the other language.
func TestCheckRejectsBlockInOtherLanguage(t *testing.T) {
	js, _ := filepath.Abs("testdata/stw/real-go.json")
	dir := langWS(t, catalogs["en"], [5]int{}, "2026-11-04")
	runDayOut(t, t.TempDir(), []string{"DAY_LANG=en"}, "briefing", js, "--dir", dir, "--date", "2026-11-04", "--time", "10:00")
	if rc, out, _ := runDayOut(t, t.TempDir(), []string{"DAY_LANG=en"}, "check", "--dir", dir, "--date", "2026-11-04"); rc != 0 {
		t.Fatalf("own block: rc %d %q", rc, out)
	}
	b := readFile(t, filepath.Join(dir, "DAYBOARD.md"))
	os.WriteFile(filepath.Join(dir, "DAYBOARD.md"), []byte(strings.Replace(b, "## stw facts", "## stw-Fakten", 1)), 0o644)
	rc, out, _ := runDayOut(t, t.TempDir(), []string{"DAY_LANG=en"}, "check", "--dir", dir, "--date", "2026-11-04")
	if rc != 1 || !strings.Contains(out, "Fakten-Block ist in Sprache de") {
		t.Errorf("rc %d %q", rc, out)
	}
}
