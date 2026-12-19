package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// N4: LOGBOOK.md and BACKLOG.md are checked for the language as well; rollover does not append to a logbook of the other language.
func TestLogbookAndBacklogLanguage(t *testing.T) {
	for _, c := range []struct{ file, active string }{{"de", "en"}, {"en", "de"}} {
		fc := catalogs[c.file]
		env := []string{"DAY_LANG=" + c.active}
		dir := langWS(t, catalogs[c.active], [5]int{0, 0, 0, 0, 1}, "2026-11-03")
		os.WriteFile(filepath.Join(dir, "LOGBOOK.md"), []byte(fc.logbook()), 0o644)
		os.WriteFile(filepath.Join(dir, "BACKLOG.md"), []byte(fc.backlog()), 0o644)
		rc, out, _ := runDayOut(t, t.TempDir(), env, "check", "--dir", dir, "--date", "2026-11-03")
		for _, want := range []string{"LOGBOOK.md: Überschrift ist in Sprache " + c.file, "BACKLOG.md: Regelzeile ist in Sprache " + c.file} {
			if rc != 1 || !strings.Contains(out, want) {
				t.Errorf("%s files, %s active: rc %d, want %q in %q", c.file, c.active, rc, want, out)
			}
		}
		before := readFile(t, filepath.Join(dir, "LOGBOOK.md"))
		board := readFile(t, filepath.Join(dir, "DAYBOARD.md"))
		rc, _, se := runDayOut(t, t.TempDir(), env, "rollover", "--dir", dir, "--date", "2026-11-04")
		if rc != 1 || !strings.Contains(se, "LOGBOOK.md") || readFile(t, filepath.Join(dir, "LOGBOOK.md")) != before || readFile(t, filepath.Join(dir, "DAYBOARD.md")) != board {
			t.Errorf("rollover: rc %d %q", rc, se)
		}
	}
}
