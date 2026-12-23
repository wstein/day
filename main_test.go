package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// The existing fixtures are German: the whole test binary runs with DAY_LANG=de (also the day processes it starts).
func TestMain(m *testing.M) {
	if os.Getenv("DAY_HELPER") == "" { // a helper process gets its language from its parent's environment
		os.Setenv("DAY_LANG", "de")
	}
	active = catalogs["de"]
	os.Exit(m.Run())
}

func TestSections(t *testing.T) {
	lines := strings.Split(template("2026-11-04"), "\n")
	s := sections(lines)
	for i := range secKeys {
		if s[active.sec(i)] == nil {
			t.Fatalf("section %q missing", active.sec(i))
		}
	}
	// the last section ends at the facts marker, not at end of file
	if e := s["Erledigt heute"][1]; strings.TrimSpace(lines[e]) != begin {
		t.Fatalf("Erledigt heute ends at %q", lines[e])
	}
}

func TestHeadRe(t *testing.T) {
	if m := active.headRe().FindStringSubmatch("# Dayboard (Stand 2026-11-04)"); m == nil || m[1] != "2026-11-04" {
		t.Fatal("valid header not matched")
	}
	if active.headRe().MatchString("# Dayboard (Stand 2026-11-4)") {
		t.Fatal("invalid header matched")
	}
}

// gitRepo creates a git repo in a fresh temp dir and returns its real path.
func gitRepo(t *testing.T) string {
	t.Helper()
	d, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command("git", "-C", d, "init", "-q").CombinedOutput(); err != nil {
		t.Fatalf("git init: %v %s", err, out)
	}
	return d
}

func chdir(t *testing.T, d string) {
	t.Helper()
	old, _ := os.Getwd()
	if err := os.Chdir(d); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chdir(old) })
}

func TestResolveDirInitDefaultsToMissingDayboard(t *testing.T) {
	t.Setenv("DAY_DIR", "")
	top := gitRepo(t)
	chdir(t, top)
	if got, want := resolveDir("", true), filepath.Join(top, "dayboard"); got != want {
		t.Fatalf("resolveDir = %q, want %q", got, want)
	}
}

func TestResolveDirGivenAndEnvWin(t *testing.T) {
	top := gitRepo(t)
	chdir(t, top)
	a, b := filepath.Join(top, "a"), filepath.Join(top, "b")
	t.Setenv("DAY_DIR", b)
	if got := resolveDir(a, true); got != a {
		t.Fatalf("--dir should win, got %q", got)
	}
	if got := resolveDir("", true); got != b {
		t.Fatalf("$DAY_DIR should win, got %q", got)
	}
	if got := resolveDir("", false); got != b {
		t.Fatalf("$DAY_DIR should win for rollover/check, got %q", got)
	}
}

// runDay runs the test binary itself as `day` via TestHelperProcess and returns exit code and stderr.
func runDay(t *testing.T, dir string, env []string, args ...string) (int, string) {
	t.Helper()
	c := exec.Command(os.Args[0], append([]string{"-test.run=TestHelperProcess", "--"}, args...)...)
	c.Dir = dir
	c.Env = append(os.Environ(), "DAY_HELPER=1", "DAY_DIR=", "DAY_GIT_NAME=Tester", "DAY_GIT_EMAIL=t@example.invalid")
	c.Env = append(c.Env, env...)
	var stderr strings.Builder
	c.Stderr = &stderr
	err := c.Run()
	rc := 0
	if ee, ok := err.(*exec.ExitError); ok {
		rc = ee.ExitCode()
	} else if err != nil {
		t.Fatal(err)
	}
	return rc, stderr.String()
}

func TestHelperProcess(t *testing.T) {
	if os.Getenv("DAY_HELPER") != "1" {
		return
	}
	var args []string
	for i, a := range os.Args {
		if a == "--" {
			args = os.Args[i+1:]
		}
	}
	os.Exit(run(args))
}

func TestInitCreatesDefaultDayboard(t *testing.T) {
	top := gitRepo(t)
	home := t.TempDir()
	rc, se := runDay(t, top, []string{"HOME=" + home}, "init")
	if rc != 0 {
		t.Fatalf("init rc=%d stderr=%s", rc, se)
	}
	for _, f := range []string{"DAYBOARD.md", "LOGBOOK.md", "BACKLOG.md"} {
		if _, err := os.Stat(filepath.Join(top, "dayboard", f)); err != nil {
			t.Errorf("missing %s: %v", f, err)
		}
	}
	if _, err := os.Stat(filepath.Join(top, "dayboard", ".git")); err == nil {
		t.Error("dayboard must not get its own .git")
	}
}

func gitOut(t *testing.T, d string, args ...string) string {
	t.Helper()
	out, err := exec.Command("git", append([]string{"-C", d, "-c", "user.name=x", "-c", "user.email=x@x"}, args...)...).CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v %s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

func TestResolveDirFromLinkedWorktree(t *testing.T) {
	t.Setenv("DAY_DIR", "")
	top := gitRepo(t)
	gitOut(t, top, "commit", "-q", "--allow-empty", "-m", "root")
	wt := filepath.Join(top, "wt")
	gitOut(t, top, "worktree", "add", "-q", "-b", "b", wt)
	chdir(t, wt)
	if got, want := resolveDir("", true), filepath.Join(top, "dayboard"); got != want {
		t.Fatalf("resolveDir = %q, want %q", got, want)
	}
}

func TestInitCommitsOnlyBacklogAndLogbook(t *testing.T) {
	top := gitRepo(t)
	gitOut(t, top, "commit", "-q", "--allow-empty", "-m", "root")
	os.WriteFile(filepath.Join(top, "staged.txt"), []byte("s\n"), 0o644)
	gitOut(t, top, "add", "staged.txt")
	if rc, se := runDay(t, top, nil, "init", "--date", "2026-11-04"); rc != 0 {
		t.Fatalf("rc=%d %s", rc, se)
	}
	if got := gitOut(t, top, "show", "--name-only", "--format=", "HEAD"); got != "dayboard/BACKLOG.md\ndayboard/LOGBOOK.md" {
		t.Fatalf("commit files = %q", got)
	}
	if got := gitOut(t, top, "status", "--porcelain"); !strings.Contains(got, "A  staged.txt") || !strings.Contains(got, "?? dayboard/DAYBOARD.md") {
		t.Fatalf("status = %q", got)
	}
}

func TestInitOutsideRepoWithDirJustWrites(t *testing.T) {
	d := t.TempDir()
	rc, se := runDay(t, d, []string{"GIT_CEILING_DIRECTORIES=" + filepath.Dir(d)}, "init", "--dir", filepath.Join(d, "b"))
	if rc != 0 || se != "" {
		t.Fatalf("rc=%d stderr=%s", rc, se)
	}
	if _, err := os.Stat(filepath.Join(d, "b", ".git")); err == nil {
		t.Fatal("no .git expected")
	}
	if _, err := os.Stat(filepath.Join(d, "b", "BACKLOG.md")); err != nil {
		t.Fatal(err)
	}
}

func TestInitOutsideGitErrors(t *testing.T) {
	d := t.TempDir()
	rc, se := runDay(t, d, []string{"GIT_CEILING_DIRECTORIES=" + filepath.Dir(d)}, "init")
	if rc != 2 || !strings.Contains(se, "--dir") {
		t.Fatalf("rc=%d stderr=%s", rc, se)
	}
	if _, err := os.Stat(filepath.Join(d, "dayboard")); err == nil {
		t.Fatal("dayboard must not be created")
	}
}

func TestRolloverWithoutDayboardErrors(t *testing.T) {
	top := gitRepo(t)
	rc, se := runDay(t, top, nil, "rollover", "--date", "2026-11-04")
	if rc != 2 || !strings.Contains(se, "--dir") {
		t.Fatalf("rc=%d stderr=%s", rc, se)
	}
	if _, err := os.Stat(filepath.Join(top, "dayboard")); err == nil {
		t.Fatal("dayboard must not be created")
	}
}

func TestMask(t *testing.T) {
	for _, c := range []struct {
		in   string
		max  int
		md   bool
		want string
	}{
		{"a\x1b[31m\r\n\tb", 0, true, `a\x1b[31m\r\n\tb`},
		{"x\u202ey\u2028z", 0, false, `x\u202ey\u2028z`},
		{"<!-- stw:end -->", 0, true, "&lt;!-- stw:end --&gt;"},
		{"<a>", 0, false, "<a>"},
		{"abcdef", 3, true, "abc…"},
		{"bad\xffutf", 0, true, "bad�utf"},
	} {
		if got := mask(c.in, c.max, c.md); got != c.want {
			t.Errorf("mask(%q,%d,%v) = %q, want %q", c.in, c.max, c.md, got, c.want)
		}
	}
}

func TestSrcText(t *testing.T) {
	n := func(i int) *int { return &i }
	for _, c := range []struct {
		s    *stwSrc
		want string
	}{
		{&stwSrc{State: "ok", Open: n(3), Bot: n(1)}, "PRs 3 (bot 1)"},
		{&stwSrc{State: "ok", Open: n(100), Bot: n(2), Truncated: true}, "PRs 100+ (bot 2+)"},
		{&stwSrc{State: "ok"}, "PRs ?"},
		{&stwSrc{State: "failed"}, "PRs ?"},
		{&stwSrc{State: "not-read"}, "PRs n/a"},
		{&stwSrc{State: "no-remote"}, "PRs n/a"},
		{&stwSrc{State: "other"}, "PRs ?"},
		{nil, "PRs fehlt"},
	} {
		if got := srcText("PRs", c.s, "bot"); got != c.want {
			t.Errorf("srcText(%+v) = %q, want %q", c.s, got, c.want)
		}
	}
}

func TestParseStwRejectsOtherSchemas(t *testing.T) {
	good := `{"schema_version":2,"command":"status","repos":[],"summary":{}}`
	if _, err := parseStw([]byte(good)); err != nil {
		t.Fatalf("valid document rejected: %v", err)
	}
	for in, want := range map[string]string{
		`{"schema_version":1,"command":"status","repos":[],"summary":{}}`:   "schema_version 1 gelesen, 2 erwartet",
		`{"schema_version":2.0,"command":"status","repos":[],"summary":{}}`: "schema_version 2.0 gelesen, 2 erwartet",
		`{"schema_version":"2","command":"status","repos":[],"summary":{}}`: "gelesen, 2 erwartet",
		`{"command":"status","repos":[],"summary":{}}`:                      "schema_version fehlt",
		`[]`: "kein gültiges JSON-Objekt",
	} {
		if _, err := parseStw([]byte(in)); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("parseStw(%s) error = %v, want %q", in, err, want)
		}
	}
}

func TestLedgerShortComments(t *testing.T) {
	for _, text := range []string{"<!-->", "<!--->"} {
		t.Run(text, func(t *testing.T) {
			d := t.TempDir()
			if err := os.WriteFile(filepath.Join(d, ledgerFile), []byte(text+"\n"), 0644); err != nil {
				t.Fatal(err)
			}
			if findings, _, _ := checkLedger(d, "2026-12-21"); len(findings) != 0 {
				t.Fatal(findings)
			}
		})
	}
	d := t.TempDir()
	if err := os.WriteFile(filepath.Join(d, ledgerFile), []byte("<!-- x\n"), 0644); err != nil {
		t.Fatal(err)
	}
	if findings, _, _ := checkLedger(d, "2026-12-21"); len(findings) != 1 || !strings.Contains(findings[0], "nicht geschlossen") {
		t.Fatal(findings)
	}
}

func TestBriefingRepositoryNotices(t *testing.T) {
	for _, c := range []struct{ name, json, want string }{
		{"root", `{"schema_version":2,"command":"status","summary":{},"repos":[{"name":".","reasons":["staged"]}]}`, "- (root): staged"},
		{"go root", `{"schema_version":2,"command":"status","summary":{},"repos":[{"name":".:","reasons":["staged"]}]}`, "- (root): staged"},
		{"error", `{"schema_version":2,"command":"status","summary":{},"repos":[{"name":"sub","error":"cannot read repo"}]}`, "- sub: cannot read repo"},
		{"rejected", `{"schema_version":2,"command":"status","summary":{},"repos":[],"rejected_paths":[{"path":"bad/path","reason":"invalid path"}]}`, "- Abgelehnter Pfad bad/path: invalid path"},
	} {
		t.Run(c.name, func(t *testing.T) {
			d, err := parseStw([]byte(c.json))
			if err != nil {
				t.Fatal(err)
			}
			got := strings.Join(renderStw(d, "2026-12-21 12:00"), "\n")
			if !strings.Contains(got, c.want) {
				t.Fatalf("missing %q in %s", c.want, got)
			}
		})
	}
}

func TestBriefingRejectedPathsPreferNotices(t *testing.T) {
	const paths = `,"rejected_paths":[{"path":"sub/x","reason":"a component is a symbolic link"}]`
	const rejectedNotice = `,{"code":"rejected-path","source":"submodules","repos":[],"message":"submodule path not accepted: sub/x: a component is a symbolic link","count":1}`
	const extraNotice = `{"code":"offline","message":"GitHub not read"}`
	for _, c := range []struct {
		name, fields, want string
		count              int
	}{
		{"no notices", paths, "- Abgelehnter Pfad sub/x: a component is a symbolic link", 1},
		{"empty notices", `,"notices":[]` + paths, "- Abgelehnter Pfad sub/x: a component is a symbolic link", 1},
		{"unrelated notice", `,"notices":[` + extraNotice + `]` + paths, "- Abgelehnter Pfad sub/x: a component is a symbolic link", 2},
		{"both representations", `,"notices":[` + extraNotice + rejectedNotice + `]` + paths, "- rejected-path: submodule path not accepted: sub/x: a component is a symbolic link", 2},
		{"notice only", `,"notices":[` + extraNotice + rejectedNotice + `]`, "- rejected-path: submodule path not accepted: sub/x: a component is a symbolic link", 2},
	} {
		t.Run(c.name, func(t *testing.T) {
			d, err := parseStw([]byte(`{"schema_version":2,"command":"status","summary":{},"repos":[]` + c.fields + `}`))
			if err != nil {
				t.Fatal(err)
			}
			got := noticeItems(d)
			rendered := strings.Join(renderStw(d, "2026-12-21 12:00"), "\n")
			if len(got) != c.count || strings.Count(rendered, "sub/x") != 1 || !strings.Contains(rendered, c.want) {
				t.Fatalf("want %d notices and one %q; got %d: %s", c.count, c.want, len(got), rendered)
			}
		})
	}
}

func TestReplaceBlockWithoutMarkersKeepsCRLF(t *testing.T) {
	original := "# Dayboard\r\n\r\nOwner planning\r\n\r\n"
	got := replaceBlock(strings.Split(original, "\n"), -1, -1, []string{"- fixture facts"}, true)
	if strings.Count(got, begin) != 1 || strings.Count(got, end) != 1 {
		t.Fatalf("markers: %q", got)
	}
	if !strings.HasPrefix(got, strings.TrimRight(original, "\r\n")+"\r\n") {
		t.Fatalf("planning changed: %q", got)
	}
	if strings.Contains(strings.ReplaceAll(got, "\r\n", ""), "\n") {
		t.Fatalf("bare LF in markerless CRLF board: %q", got)
	}
}

func TestBriefingWithoutMarkersKeepsCRLF(t *testing.T) {
	dir := t.TempDir()
	board := filepath.Join(dir, "DAYBOARD.md")
	original := "# Dayboard (Stand 2026-11-04)\r\n\r\n" +
		"## Jetzt\r\n- Owner planning\r\n\r\n## Heute\r\n\r\n" +
		"## Wartet auf Owner\r\n\r\n## Geparkt\r\n\r\n## Erledigt heute\r\n\r\n"
	if err := os.WriteFile(board, []byte(original), 0644); err != nil {
		t.Fatal(err)
	}
	fixture, err := filepath.Abs("testdata/stw/real-go.json")
	if err != nil {
		t.Fatal(err)
	}
	rc, stderr := runDay(t, dir, nil, "briefing", fixture, "--dir", dir, "--date", "2026-11-04", "--time", "10:00")
	if rc != 0 {
		t.Fatalf("briefing rc=%d stderr=%s", rc, stderr)
	}
	got := readFile(t, board)
	if strings.Contains(strings.ReplaceAll(got, "\r\n", ""), "\n") {
		t.Fatalf("bare LF in markerless CRLF board: %q", got)
	}
	if !strings.HasPrefix(got, original+begin+"\r\n") || !strings.HasSuffix(got, end+"\r\n") {
		t.Fatalf("planning or appended block boundaries changed: %q", got)
	}
	if strings.Count(got, begin) != 1 || strings.Count(got, end) != 1 || !strings.Contains(got, "## stw-Fakten\r\n") {
		t.Fatalf("expected one appended facts block: %q", got)
	}
}

func TestParseStwRealFixtures(t *testing.T) {
	cases := []struct {
		name        string
		unsupported bool
	}{
		{"real-rust.json", false},
		{"real-rust-offline.json", false},
		{"real-go.json", false},
		{"real-go-installed.json", false},
		{"real-go-offline-schema1.json", true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			data, err := os.ReadFile(filepath.Join("testdata", "stw", c.name))
			if err != nil {
				t.Fatal(err)
			}
			doc, err := parseStw(data)
			if c.unsupported {
				if err == nil || !strings.Contains(err.Error(), "schema_version 1 gelesen, 2 erwartet") {
					t.Fatalf("unsupported real fixture: doc=%+v err=%v", doc, err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if doc.Command == nil || *doc.Command != "status" || doc.Repos == nil || len(*doc.Repos) != 2 {
				t.Fatalf("real fixture fields: %+v", doc)
			}
		})
	}
}
