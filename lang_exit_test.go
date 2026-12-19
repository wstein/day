package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// N5: a board whose content is refused (head, section, language) exits 1 in rollover; a missing file or bad usage exits 2.
func TestRolloverExitCodes(t *testing.T) {
	en := catalogs["en"]
	env := []string{"DAY_LANG=en"}
	dir := langWS(t, en, [5]int{}, "2026-11-03")
	os.WriteFile(filepath.Join(dir, "DAYBOARD.md"), []byte("# nonsense\n"), 0o644)
	if rc, _, se := runDayOut(t, t.TempDir(), env, "rollover", "--dir", dir, "--date", "2026-11-04"); rc != 1 || !strings.Contains(se, "Kopfzeile") {
		t.Errorf("invalid head: rc %d %q", rc, se)
	}
	os.WriteFile(filepath.Join(dir, "DAYBOARD.md"), []byte(strings.Replace(langBoard(en, "2026-11-03", [5]int{}), "## Done today", "## X", 1)), 0o644)
	if rc, _, se := runDayOut(t, t.TempDir(), env, "rollover", "--dir", dir, "--date", "2026-11-04"); rc != 1 || !strings.Contains(se, "Done today") {
		t.Errorf("missing section: rc %d %q", rc, se)
	}
	os.Remove(filepath.Join(dir, "DAYBOARD.md"))
	if rc, _, _ := runDayOut(t, t.TempDir(), env, "rollover", "--dir", dir, "--date", "2026-11-04"); rc != 2 {
		t.Errorf("missing board: rc %d, want 2", rc)
	}
}
