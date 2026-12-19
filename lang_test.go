package main

import (
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"testing"
)

// langBoard builds a board in the language of c; n[i] is the number of entries of section i.
func langBoard(c *catalog, date string, n [5]int) string {
	var b strings.Builder
	b.WriteString(c.headLine(date) + "\n")
	for i := range secKeys {
		fmt.Fprintf(&b, "\n## %s\n", c.sec(i))
		for k := 1; k <= n[i]; k++ {
			fmt.Fprintf(&b, "- e%d; %s: x\n", k, strings.TrimPrefix(c.w("done_when"), "; "))
		}
	}
	b.WriteString("\n" + begin + "\nfacts\n" + end + "\n")
	return b.String()
}

func langRegister(c *catalog) string {
	return c.w("decisions_title") + "\n<!--\nformat\n-->\n" +
		"- D-20261103-01 | 2026-11-03 | owner | decided | workspace | - | Erste. | chat 2026-11-03\n" +
		"- D-20261104-01 | 2026-11-04 | coordinator | proposed | day | - | Zweite. | chat 2026-11-04\n"
}

// langWS writes a dayboard folder in language c (and a git-free workspace around it).
func langWS(t *testing.T, c *catalog, n [5]int, date string) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "dayboard")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	for name, text := range map[string]string{
		"DAYBOARD.md":    langBoard(c, date, n),
		"LOGBOOK.md":     c.logbook(),
		"BACKLOG.md":     c.backlog(),
		decisionsFile:    langRegister(c),
		"debt-ledger.md": c.w("ledger_title") + "\n- 2026-11-04 | a.go:1 | fix | review abcdef0\n",
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func TestCatalogsHaveTheSameKeys(t *testing.T) {
	want := append([]string{}, langKeys...)
	sort.Strings(want)
	if len(catalogs) < 2 {
		t.Fatalf("catalogs = %v", knownLangs())
	}
	for code, c := range catalogs {
		var got []string
		for k, v := range c.m {
			got = append(got, k)
			if strings.TrimSpace(v) == "" {
				t.Errorf("%s: key %s is empty", code, k)
			}
		}
		sort.Strings(got)
		if !reflect.DeepEqual(got, want) {
			t.Errorf("%s: keys %v, want %v", code, got, want)
		}
	}
}

func TestResolveLangPrecedence(t *testing.T) {
	dir := t.TempDir()
	cases := []struct {
		name, flag, env, file, want, src string
	}{
		{"default", "", "", "", "en", "default"},
		{"file", "", "", "de\n", "de", langFile},
		{"file with blanks", "", "", "  de \n\n", "de", langFile},
		{"env beats file", "", "en", "de", "en", "DAY_LANG"},
		{"flag beats env", "de", "en", "en", "de", "--lang"},
		{"flag beats file", "en", "", "de", "en", "--lang"},
		{"empty file is unset", "", "", "\n", "en", "default"},
		{"file with CRLF", "", "", "de\r\n", "de", langFile},
		{"file with BOM", "", "", "\ufeffde\n", "de", langFile},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Setenv("DAY_LANG", c.env)
			p := filepath.Join(dir, langFile)
			os.Remove(p)
			if c.file != "" {
				if err := os.WriteFile(p, []byte(c.file), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			got, src := resolveLang(c.flag, dir)
			if got.code != c.want || src != c.src {
				t.Fatalf("got %s from %s, want %s from %s", got.code, src, c.want, c.src)
			}
		})
	}
}

func TestUnknownLanguageListsKnownOnes(t *testing.T) {
	dir := langWS(t, catalogs["en"], [5]int{}, "2026-11-04")
	for _, env := range [][]string{{"DAY_LANG=fr"}, nil} {
		args := []string{"check", "--dir", dir, "--date", "2026-11-04"}
		if env == nil {
			args = append(args, "--lang", "fr")
		}
		rc, _, se := runDayOut(t, t.TempDir(), env, args...)
		if rc != 2 || !strings.Contains(se, "`fr`") || !strings.Contains(se, "bekannt: de, en") {
			t.Errorf("env %v: rc %d stderr %q", env, rc, se)
		}
	}
}

// The same scenarios in every language.
func TestScenariosInEachLanguage(t *testing.T) {
	for _, code := range knownLangs() {
		c := catalogs[code]
		env := []string{"DAY_LANG=" + code}
		t.Run(code+"/check", func(t *testing.T) {
			dir := langWS(t, c, [5]int{1, 3, 5, 0, 2}, "2026-11-04")
			if rc, out, _ := runDayOut(t, t.TempDir(), env, "check", "--dir", dir, "--date", "2026-11-04"); rc != 0 {
				t.Fatalf("valid board: rc %d %q", rc, out)
			}
			dir = langWS(t, c, [5]int{2, 4, 6, 0, 0}, "2026-11-04")
			rc, out, _ := runDayOut(t, t.TempDir(), env, "check", "--dir", dir, "--date", "2026-11-04")
			for i, lim := range []int{1, 3, 5} {
				want := fmt.Sprintf("%s: %d Einträge (max %d)", c.sec(i), lim+1, lim)
				if rc != 1 || !strings.Contains(out, want) {
					t.Errorf("limit %s: rc %d, want %q in %q", c.sec(i), rc, want, out)
				}
			}
			os.WriteFile(filepath.Join(dir, "DAYBOARD.md"), []byte(strings.Replace(langBoard(c, "2026-11-04", [5]int{}), "## "+c.sec(3)+"\n", "", 1)), 0o644)
			rc, out, _ = runDayOut(t, t.TempDir(), env, "check", "--dir", dir, "--date", "2026-11-04")
			if want := c.sec(3) + ": Abschnitt fehlt (erwartet `" + c.sec(3) + "`"; rc != 1 || !strings.Contains(out, want) {
				t.Errorf("missing section: rc %d, want %q in %q", rc, want, out)
			}
		})
		t.Run(code+"/rollover", func(t *testing.T) {
			dir := langWS(t, c, [5]int{1, 0, 0, 0, 2}, "2026-11-03")
			rc, out, se := runDayOut(t, t.TempDir(), env, "rollover", "--dir", dir, "--date", "2026-11-04")
			if rc != 0 {
				t.Fatalf("rc %d %q %q", rc, out, se)
			}
			board := readFile(t, filepath.Join(dir, "DAYBOARD.md"))
			if !strings.HasPrefix(board, c.headLine("2026-11-04")+"\n") {
				t.Errorf("head: %q", board[:40])
			}
			if lb := readFile(t, filepath.Join(dir, "LOGBOOK.md")); !strings.HasPrefix(lb, c.logbook()) || !strings.Contains(lb, "## 2026-11-03\n- e1;") {
				t.Errorf("logbook: %q", lb)
			}
			if rc, out, _ := runDayOut(t, t.TempDir(), env, "check", "--dir", dir, "--date", "2026-11-04"); rc != 0 {
				t.Errorf("check after rollover: rc %d %q", rc, out)
			}
		})
		t.Run(code+"/briefing", func(t *testing.T) {
			dir := langWS(t, c, [5]int{1, 0, 0, 0, 0}, "2026-11-04")
			js, _ := filepath.Abs("testdata/stw/real-go.json")
			rc, out, se := runDayOut(t, t.TempDir(), env, "briefing", js, "--print", "--dir", dir, "--date", "2026-11-04", "--time", "10:00")
			// the short form cuts the entry at the "done when" phrase of the language
			if rc != 0 || !strings.Contains(out, c.sec(0)+" (1):\n  - e1\n") || strings.Contains(out, "Abschnitt fehlt") {
				t.Errorf("rc %d out %q err %q", rc, out, se)
			}
		})
		t.Run(code+"/decisions", func(t *testing.T) {
			dir := langWS(t, c, [5]int{}, "2026-11-04")
			if rc, out, _ := runDayOut(t, t.TempDir(), env, "decisions", "list", "--dir", dir); rc != 0 || !strings.Contains(out, "D-20261104-01") {
				t.Errorf("list: rc %d %q", rc, out)
			}
			if rc, out, _ := runDayOut(t, t.TempDir(), env, "decisions", "open", "--dir", dir); rc != 0 || strings.Contains(out, "D-20261103-01") || !strings.Contains(out, "D-20261104-01") {
				t.Errorf("open: rc %d %q", rc, out)
			}
			add := append(addArgs(dir, map[string]string{"--supersedes": "D-20261103-01"}), "--chartroom", t.TempDir())
			if rc, out, _ := runDayOut(t, t.TempDir(), env, add...); rc != 0 {
				t.Fatalf("add --supersedes: rc %d %q", rc, out)
			}
			reg := readFile(t, filepath.Join(dir, decisionsFile))
			if want := "; " + c.w("superseded_by") + " D-20261118-01."; !strings.Contains(reg, want) {
				t.Errorf("phrase %q not in %q", want, reg)
			}
			if rc, out, _ := runDayOut(t, t.TempDir(), env, "check", "--dir", dir, "--date", "2026-11-18"); rc != 1 || !strings.Contains(out, "Kopfzeile: Datum") || strings.Contains(out, "DECISIONS.md") {
				t.Errorf("check after add: rc %d %q", rc, out)
			}
		})
		t.Run(code+"/init", func(t *testing.T) {
			dir := filepath.Join(t.TempDir(), "dayboard")
			rc, out, _ := runDayOut(t, t.TempDir(), []string{"DAY_LANG="}, "init", "--dir", dir, "--date", "2026-11-04", "--lang", code)
			if rc != 0 {
				t.Fatalf("init: rc %d %q", rc, out)
			}
			if got := readFile(t, filepath.Join(dir, "DAYBOARD.md")); got != c.template("2026-11-04") {
				t.Errorf("board: %q", got)
			}
			if readFile(t, filepath.Join(dir, "LOGBOOK.md")) != c.logbook() || readFile(t, filepath.Join(dir, "BACKLOG.md")) != c.backlog() {
				t.Error("logbook or backlog differ from the catalog")
			}
			_, err := os.Stat(filepath.Join(dir, langFile))
			if (code != "en") != (err == nil) {
				t.Errorf(".day-lang present = %v for %s", err == nil, code)
			}
			// the files alone are enough for the next command (no flag, no env)
			if rc, out, _ := runDayOut(t, t.TempDir(), []string{"DAY_LANG="}, "check", "--dir", dir, "--date", "2026-11-04"); rc != 0 {
				t.Errorf("check: rc %d %q", rc, out)
			}
		})
	}
}

func TestInitDefaultsToEnglishWithoutLangFile(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "dayboard")
	if rc, out, _ := runDayOut(t, t.TempDir(), []string{"DAY_LANG="}, "init", "--dir", dir, "--date", "2026-11-04"); rc != 0 {
		t.Fatalf("rc %d %q", rc, out)
	}
	if !strings.HasPrefix(readFile(t, filepath.Join(dir, "DAYBOARD.md")), "# Dayboard (as of 2026-11-04)\n") {
		t.Error("board is not English")
	}
	if _, err := os.Stat(filepath.Join(dir, langFile)); err == nil {
		t.Error(".day-lang written for en")
	}
}

// A file in the other language is refused by every command that reads it, in both directions.
func TestWrongLanguageIsRejected(t *testing.T) {
	jsPath, _ := filepath.Abs("testdata/stw/real-go.json")
	for _, c := range []struct{ file, active string }{{"de", "en"}, {"en", "de"}} {
		fc, ac := catalogs[c.file], catalogs[c.active]
		env := []string{"DAY_LANG=" + c.active}
		dir := langWS(t, fc, [5]int{1, 0, 0, 0, 1}, "2026-11-03")
		before := map[string]string{}
		for _, n := range []string{"DAYBOARD.md", "LOGBOOK.md", decisionsFile} {
			before[n] = readFile(t, filepath.Join(dir, n))
		}
		cmds := map[string][]string{
			"check":    {"check", "--dir", dir, "--date", "2026-11-04"},
			"rollover": {"rollover", "--dir", dir, "--date", "2026-11-04"},
			"briefing": {"briefing", "--print", "--dir", dir, "--date", "2026-11-04", jsPath},
			"dec list": {"decisions", "list", "--dir", dir},
			"dec open": {"decisions", "open", "--dir", dir},
			"dec add":  addArgs(dir, nil),
		}
		for name, args := range cmds {
			rc, out, se := runDayOut(t, t.TempDir(), env, args...)
			all := out + se
			want := "Sprache " + c.file
			if strings.HasPrefix(name, "dec") {
				want = "erwartet `" + ac.w("decisions_title") + "`"
			}
			if rc != 1 || !strings.Contains(all, want) || !strings.Contains(all, "Sprache "+c.active) && !strings.Contains(all, "aktiv ist "+c.active) || !strings.Contains(all, ".day-lang") {
				t.Errorf("%s files, %s active, %s: rc %d, want %q in %q", c.file, c.active, name, rc, want, all)
			}
		}
		for n, text := range before {
			if readFile(t, filepath.Join(dir, n)) != text {
				t.Errorf("%s changed by a refused command", n)
			}
		}
		// the ledger heading is checked as well
		rc, out, _ := runDayOut(t, t.TempDir(), env, "check", "--dir", dir, "--date", "2026-11-04")
		if !strings.Contains(out, "debt-ledger.md: Zeile 1: Überschrift ist in Sprache "+c.file) || rc != 1 {
			t.Errorf("ledger heading: rc %d %q", rc, out)
		}
	}
}

// Mixed files (English head, German sections) are not tolerated.
func TestMixedBoardIsNotTolerated(t *testing.T) {
	dir := langWS(t, catalogs["en"], [5]int{}, "2026-11-04")
	mixed := strings.Replace(langBoard(catalogs["en"], "2026-11-04", [5]int{}), "## Today", "## Heute", 1)
	os.WriteFile(filepath.Join(dir, "DAYBOARD.md"), []byte(mixed), 0o644)
	rc, out, _ := runDayOut(t, t.TempDir(), []string{"DAY_LANG=en"}, "check", "--dir", dir, "--date", "2026-11-04")
	if rc != 1 || !strings.Contains(out, "Today: Abschnitt fehlt (erwartet `Today`; Sprache en") {
		t.Errorf("rc %d %q", rc, out)
	}
}

// Flag beats $DAY_LANG beats .day-lang, seen through a command.
func TestLanguageChoiceThroughCommands(t *testing.T) {
	dir := langWS(t, catalogs["de"], [5]int{}, "2026-11-04")
	os.WriteFile(filepath.Join(dir, langFile), []byte("en\n"), 0o644)
	check := func(env []string, extra ...string) int {
		rc, _, _ := runDayOut(t, t.TempDir(), env, append([]string{"check", "--dir", dir, "--date", "2026-11-04"}, extra...)...)
		return rc
	}
	if rc := check([]string{"DAY_LANG="}); rc != 1 {
		t.Errorf("file en on a de board: rc %d, want 1", rc)
	}
	if rc := check([]string{"DAY_LANG=de"}); rc != 0 {
		t.Errorf("env de beats file en: rc %d, want 0", rc)
	}
	if rc := check([]string{"DAY_LANG=en"}, "--lang", "de"); rc != 0 {
		t.Errorf("flag de beats env en: rc %d, want 0", rc)
	}
	if rc := check([]string{"DAY_LANG=de"}, "--lang", "en"); rc != 1 {
		t.Errorf("flag en beats env de: rc %d, want 1", rc)
	}
}

// The block that briefing writes between the markers is in the active language, in a fresh run and in a stale note.
func TestBriefingBlockInEachLanguage(t *testing.T) {
	js, _ := filepath.Abs("testdata/stw/real-go.json")
	broken, _ := filepath.Abs("testdata/stw/broken.json")
	cases := []struct {
		code                                         string
		heading, stand, counts, actions, notes, none string
		stale, otherWord, summary, all               string
	}{
		{"en", "## stw facts", "As of 2026-11-04 10:00, source: stw status --json", "Counts:", "Action items (", "Notes (", "- none", "; stale since 2026-11-04 10:00", "stw-Fakten", "Summary: ", "- All: "},
		{"de", "## stw-Fakten", "Stand 2026-11-04 10:00, Quelle: stw status --json", "Zähler:", "Handlungspunkte (", "Hinweise (", "- keine", "; veraltet seit 2026-11-04 10:00", "stw facts", "Zusammenfassung: ", "- Gesamt: "},
	}
	for _, c := range cases {
		t.Run(c.code, func(t *testing.T) {
			env := []string{"DAY_LANG=" + c.code}
			dir := langWS(t, catalogs[c.code], [5]int{1, 0, 0, 0, 0}, "2026-11-04")
			rc, out, se := runDayOut(t, t.TempDir(), env, "briefing", js, "--dir", dir, "--date", "2026-11-04", "--time", "10:00")
			board := readFile(t, filepath.Join(dir, "DAYBOARD.md"))
			if rc != 0 {
				t.Fatalf("rc %d %q %q", rc, out, se)
			}
			for _, w := range []string{c.heading, c.stand, c.counts, c.actions, c.notes, c.summary, c.all} {
				if !strings.Contains(board, w) {
					t.Errorf("board lacks %q:\n%s", w, board)
				}
			}
			if strings.Contains(board, c.otherWord) {
				t.Errorf("board holds the other language (%q)", c.otherWord)
			}
			// a second run replaces the block (it does not append one)
			runDayOut(t, t.TempDir(), env, "briefing", js, "--dir", dir, "--date", "2026-11-04", "--time", "10:00")
			if n := strings.Count(readFile(t, filepath.Join(dir, "DAYBOARD.md")), c.heading); n != 1 {
				t.Errorf("heading count %d after the second run", n)
			}
			// stw data not readable: the old block stays and gets the note, in the language
			rc, _, se = runDayOut(t, t.TempDir(), env, "briefing", broken, "--dir", dir, "--date", "2026-11-04", "--time", "10:00")
			board = readFile(t, filepath.Join(dir, "DAYBOARD.md"))
			if rc != 0 || strings.Count(board, c.stale) != 1 {
				t.Errorf("stale note: rc %d %q, board:\n%s", rc, se, board)
			}
		})
	}
}

// A kept block in the other language is refused (the note could not be placed), not edited.
func TestBriefingStaleBlockInOtherLanguageIsRejected(t *testing.T) {
	js, _ := filepath.Abs("testdata/stw/real-go.json")
	broken, _ := filepath.Abs("testdata/stw/broken.json")
	dir := langWS(t, catalogs["en"], [5]int{}, "2026-11-04")
	runDayOut(t, t.TempDir(), []string{"DAY_LANG=en"}, "briefing", js, "--dir", dir, "--date", "2026-11-04", "--time", "10:00")
	before := readFile(t, filepath.Join(dir, "DAYBOARD.md"))
	// the head says de, the block stays English: a mixed file
	mixed := strings.Replace(before, "(as of", "(Stand", 1)
	os.WriteFile(filepath.Join(dir, "DAYBOARD.md"), []byte(mixed), 0o644)
	rc, _, se := runDayOut(t, t.TempDir(), []string{"DAY_LANG=de"}, "briefing", broken, "--dir", dir, "--date", "2026-11-04", "--time", "10:00")
	if rc != 1 || !strings.Contains(se, "stw facts") || !strings.Contains(se, ".day-lang") || readFile(t, filepath.Join(dir, "DAYBOARD.md")) != mixed {
		t.Errorf("rc %d %q", rc, se)
	}
}

// N2 and N3: an empty --lang is an argument error; a register in the other language yields one finding only.
func TestEmptyLangFlagAndWrongRegisterFindings(t *testing.T) {
	dir := langWS(t, catalogs["en"], [5]int{}, "2026-11-04")
	rc, _, se := runDayOut(t, t.TempDir(), []string{"DAY_LANG=en"}, "check", "--dir", dir, "--lang", "")
	if rc != 2 || !strings.Contains(se, "--lang") {
		t.Errorf("empty --lang: rc %d %q", rc, se)
	}
	// register with a superseded row: the German phrase would add a finding per row if the rows were read
	reg := catalogs["en"].w("decisions_title") + "\n- D-20261103-01 | 2026-11-03 | owner | superseded | day | - | A; superseded by D-20261104-01. | chat 2026-11-03\n- D-20261104-01 | 2026-11-04 | owner | decided | day | D-20261103-01 | B. | chat 2026-11-04\n"
	os.WriteFile(filepath.Join(dir, decisionsFile), []byte(reg), 0o644)
	_, out, _ := runDayOut(t, t.TempDir(), []string{"DAY_LANG=de"}, "check", "--dir", dir, "--date", "2026-11-04", "--lang", "de")
	if n := strings.Count(out, "DECISIONS.md:"); n != 1 {
		t.Errorf("%d DECISIONS.md findings, want 1:\n%s", n, out)
	}
}
