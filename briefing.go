// briefing: `day briefing` collects the facts of `stw status --json` into its own marked block of DAYBOARD.md (between
// <!-- stw:begin --> and <!-- stw:end -->) and prints a short overview. The planning sections of the board belong to the
// coordinator and are never touched. Everything read from the JSON is untrusted text: control characters are masked,
// lengths are bounded and "<", ">" are written as entities, so no name, title or message can forge a marker or a heading.
package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"syscall"
	"time"
	"unicode"
)

const (
	stwSchema    = 2                // the only schema_version of stw status --json that day reads
	stwTimeout   = 60 * time.Second // limit for the stw run; $DAY_STW_TIMEOUT_SEC overrides it (tests)
	stwMaxBytes  = 16 << 20
	briefingTopN = 10 // action items shown
	briefingRepo = 60 // count lines shown
	nameMax      = 40
	textMax      = 120
	maxReasons   = 5 // reasons shown per repository
)

// ---- untrusted text ----

// mask returns s cut to max runes ("…" marks a cut), with control, format (bidi, zero width) and line/paragraph
// separator characters written visibly (\n, \x1b, U+202E). With md, "<" and ">" become entities.
func mask(s string, max int, md bool) string {
	s = strings.ToValidUTF8(s, "�")
	r := []rune(s)
	cut := false
	if max > 0 && len(r) > max {
		r, cut = r[:max], true
	}
	var b strings.Builder
	for _, c := range r {
		switch {
		case c == '\n':
			b.WriteString(`\n`)
		case c == '\r':
			b.WriteString(`\r`)
		case c == '\t':
			b.WriteString(`\t`)
		case unicode.In(c, unicode.Cc, unicode.Cf, unicode.Zl, unicode.Zp):
			if c < 0x100 {
				fmt.Fprintf(&b, `\x%02x`, c)
			} else {
				fmt.Fprintf(&b, `\u%04x`, c)
			}
		case md && c == '<':
			b.WriteString("&lt;")
		case md && c == '>':
			b.WriteString("&gt;")
		default:
			b.WriteRune(c)
		}
	}
	if cut {
		b.WriteString("…")
	}
	return b.String()
}

func safe(s string, max int) string { return mask(s, max, true) }

// ---- the JSON of stw status (schema 2) ----

type stwSrc struct {
	State     string `json:"state"`
	Open      *int   `json:"open"`
	Bot       *int   `json:"bot"`
	Bug       *int   `json:"bug"`
	Truncated bool   `json:"truncated"`
}

type stwCounts struct {
	PRs      *stwSrc `json:"pull_requests"`
	Issues   *stwSrc `json:"issues"`
	Branches *struct {
		Local  *int `json:"local"`
		Remote *int `json:"remote"`
	} `json:"branches"`
	Worktrees *int `json:"worktrees"`
	Stash     *int `json:"stash"`
}

type stwRepo struct {
	Name         *string    `json:"name"`
	Attention    *bool      `json:"attention"`
	Reasons      []string   `json:"reasons"`
	Error        *string    `json:"error"`
	Counts       *stwCounts `json:"counts"`
	PullRequests *struct {
		Error *string `json:"error"`
	} `json:"pull_requests"`
}

// Go stw supplies actions and notices; Rust stw also supplies notices in newer versions.
type stwAction struct {
	Priority string `json:"priority"`
	Category string `json:"category"`
	Repo     string `json:"repo"`
	Title    string `json:"title"`
}

type stwNotice struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

type stwDoc struct {
	Command *string    `json:"command"`
	Repos   *[]stwRepo `json:"repos"`
	Summary *struct {
		Total     *int `json:"total"`
		Repos     *int `json:"repos"`
		Attention *int `json:"attention"`
	} `json:"summary"`
	Totals        *stwCounts   `json:"totals"`
	Github        *bool        `json:"github"`
	GithubNote    *string      `json:"github_note"`
	Actions       *[]stwAction `json:"actions"`
	Notices       *[]stwNotice `json:"notices"`
	RejectedPaths []struct {
		Path   string `json:"path"`
		Reason string `json:"reason"`
	} `json:"rejected_paths"`
}

func displayRepoName(name string) string {
	if name == "." || name == ".:" {
		return "(root)"
	}
	return name
}
func (r stwRepo) name() string { return displayRepoName(*r.Name) }

// parseStw checks the schema version and the required fields; the error text is the reason shown to the owner.
func parseStw(data []byte) (*stwDoc, error) {
	var top map[string]json.RawMessage
	if len(bytes.TrimSpace(data)) == 0 {
		return nil, errors.New("leere Ausgabe")
	}
	if err := json.Unmarshal(data, &top); err != nil {
		return nil, errors.New("kein gültiges JSON-Objekt: " + mask(err.Error(), 100, true))
	}
	v, ok := top["schema_version"]
	if !ok {
		return nil, fmt.Errorf("schema_version fehlt (erwartet %d)", stwSchema)
	}
	if string(bytes.TrimSpace(v)) != strconv.Itoa(stwSchema) {
		return nil, fmt.Errorf("schema_version %s gelesen, %d erwartet", mask(string(bytes.TrimSpace(v)), 20, true), stwSchema)
	}
	var d stwDoc
	if err := json.Unmarshal(data, &d); err != nil {
		return nil, errors.New("JSON passt nicht zum Schema: " + mask(err.Error(), 100, true))
	}
	if d.Command == nil || *d.Command != "status" {
		return nil, errors.New(`Pflichtfeld command fehlt oder ist nicht "status"`)
	}
	if d.Repos == nil {
		return nil, errors.New("Pflichtfeld repos fehlt")
	}
	if d.Summary == nil {
		return nil, errors.New("Pflichtfeld summary fehlt")
	}
	for i, r := range *d.Repos {
		if r.Name == nil {
			return nil, fmt.Errorf("Pflichtfeld repos[%d].name fehlt", i)
		}
	}
	return &d, nil
}

// ---- rendering of the block ----

func numText(n *int) string {
	if n == nil || *n < 0 {
		return "?"
	}
	return strconv.Itoa(*n)
}

// srcText mirrors the text of stw status: "n+" is a lower bound, "?" is not readable, "n/a" is not read. Never 0 for
// something that was not read.
func srcText(label string, s *stwSrc, sub string) string {
	if s == nil {
		return label + " " + active.w("stw_missing")
	}
	switch s.State {
	case "ok":
		if s.Open == nil || *s.Open < 0 {
			return label + " ?"
		}
		plus := ""
		if s.Truncated {
			plus = "+"
		}
		n := s.Bot
		if sub == "bug" {
			n = s.Bug
		}
		return fmt.Sprintf("%s %s%s (%s %s%s)", label, numText(s.Open), plus, sub, numText(n), plus)
	case "not-read", "no-remote":
		return label + " n/a"
	}
	return label + " ?"
}

func countsText(c *stwCounts) string {
	br := "Branches " + active.w("stw_missing")
	if c.Branches != nil {
		br = fmt.Sprintf("Branches %s/%s", numText(c.Branches.Local), numText(c.Branches.Remote))
	}
	return strings.Join([]string{srcText("PRs", c.PRs, "bot"), srcText("Issues", c.Issues, "bug"), br,
		"Worktrees " + numText(c.Worktrees), "Stash " + numText(c.Stash)}, " | ")
}

func attention(r stwRepo) bool {
	if r.Attention != nil {
		return *r.Attention
	}
	return len(r.Reasons) > 0
}

var prioRank = map[string]int{"red": 0, "yellow": 1, "green": 2, "blue": 3, "violet": 4}

// actionItems returns the lines of the action list: the Go engine's actions by priority (stable), otherwise the
// repositories with an attention reason in the order of the JSON (the Rust stw has no priority).
func actionItems(d *stwDoc) []string {
	var out []string
	if d.Actions != nil {
		acts := append([]stwAction(nil), *d.Actions...)
		rank := func(p string) int {
			if r, ok := prioRank[p]; ok {
				return r
			}
			return len(prioRank)
		}
		sort.SliceStable(acts, func(i, j int) bool { return rank(acts[i].Priority) < rank(acts[j].Priority) })
		for _, a := range acts {
			out = append(out, fmt.Sprintf("%s %s %s: %s", safe(a.Priority, 10), safe(a.Category, 30), safe(displayRepoName(a.Repo), nameMax), safe(a.Title, textMax)))
		}
		return out
	}
	for _, r := range *d.Repos {
		if !attention(r) {
			continue
		}
		var rs []string
		for i, x := range r.Reasons {
			if i == maxReasons {
				rs = append(rs, "…")
				break
			}
			rs = append(rs, safe(x, 30))
		}
		out = append(out, safe(r.name(), nameMax)+": "+strings.Join(rs, ", "))
	}
	return out
}

func (d *stwDoc) fromActions() bool { return d.Actions != nil }

func noticeItems(d *stwDoc) []string {
	var out []string
	hasRejectedNotices := false
	if d.Notices != nil {
		for _, n := range *d.Notices {
			if n.Code == "rejected-path" {
				hasRejectedNotices = true
			}
			out = append(out, safe(n.Code, 30)+": "+safe(n.Message, textMax))
		}
	} else if d.GithubNote != nil && *d.GithubNote != "" {
		out = append(out, safe(*d.GithubNote, textMax))
	}
	for _, r := range *d.Repos {
		n := safe(r.name(), nameMax)
		if r.Error != nil {
			out = append(out, n+": "+safe(*r.Error, textMax))
		}
		switch {
		case d.Notices == nil && r.PullRequests != nil && r.PullRequests.Error != nil:
			out = append(out, n+": "+active.w("stw_prs_not_read")+" ("+safe(*r.PullRequests.Error, textMax)+")")
		}
		if d.Notices == nil && r.Error == nil && r.Counts != nil && r.Counts.Issues != nil && r.Counts.Issues.State == "failed" {
			out = append(out, n+": "+active.w("stw_issues_not_read"))
		}
	}
	// Current stw includes the same rejected paths in its notices array. The
	// structured field is a fallback for documents without rejected-path notices.
	if !hasRejectedNotices {
		for _, rejected := range d.RejectedPaths {
			out = append(out, active.w("stw_rejected_path")+" "+safe(rejected.Path, nameMax)+": "+safe(rejected.Reason, textMax))
		}
	}
	return out
}

func more(n int) string { return fmt.Sprintf("- "+active.w("stw_more"), n) }

// renderStw returns the lines between the markers (heading included).
func renderStw(d *stwDoc, stand string) []string {
	repos := *d.Repos
	out := []string{active.w("stw_heading"), "", fmt.Sprintf("%s %s, %s: stw status --json (schema %d)", active.w("stw_stand"), stand, active.w("stw_source"), stwSchema), "", active.w("stw_counts")}
	haveCounts := d.Totals != nil
	for _, r := range repos {
		haveCounts = haveCounts || r.Counts != nil
	}
	if !haveCounts {
		out = append(out, "- "+active.w("stw_no_counts"))
	} else {
		for i, r := range repos {
			if i == briefingRepo {
				out = append(out, more(len(repos)-i))
				break
			}
			if r.Counts == nil {
				out = append(out, "- "+safe(r.name(), nameMax)+": "+active.w("stw_no_counts"))
			} else {
				out = append(out, "- "+safe(r.name(), nameMax)+": "+countsText(r.Counts))
			}
		}
		if d.Totals == nil {
			out = append(out, "- "+active.w("stw_all")+": "+active.w("stw_no_counts"))
		} else {
			out = append(out, "- "+active.w("stw_all")+": "+countsText(d.Totals))
		}
	}
	items := actionItems(d)
	itemLabel, noteFmt := active.w("stw_attention"), active.w("stw_notes_derived")
	if d.fromActions() {
		itemLabel = active.w("stw_actions")
	}
	if d.Notices != nil {
		noteFmt = active.w("stw_notes")
	}
	out = append(out, "", fmt.Sprintf("%s (%d):", itemLabel, len(items)))
	if len(items) == 0 {
		out = append(out, "- "+active.w("stw_none"))
	}
	for i, it := range items {
		if i == briefingTopN {
			out = append(out, more(len(items)-i))
			break
		}
		out = append(out, "- "+it)
	}
	notes := noticeItems(d)
	out = append(out, "", fmt.Sprintf(noteFmt, len(notes)))
	if len(notes) == 0 {
		out = append(out, "- "+active.w("stw_none"))
	}
	for i, n := range notes {
		if i == briefingTopN {
			out = append(out, more(len(notes)-i))
			break
		}
		out = append(out, "- "+n)
	}
	total, att := len(repos), len(items)
	if d.Summary.Total != nil {
		total = *d.Summary.Total
	} else if d.Summary.Repos != nil {
		total = *d.Summary.Repos
	}
	if d.Summary.Attention != nil {
		att = *d.Summary.Attention
	}
	sum := fmt.Sprintf(active.w("stw_sum_ok"), total)
	if att > 0 {
		sum = fmt.Sprintf(active.w("stw_sum_att"), att, total)
	}
	if d.Github != nil && !*d.Github {
		sum += active.w("stw_no_github")
	}
	return append(out, "", active.w("stw_summary")+" "+sum)
}

// ---- running stw ----

type limitBuf struct {
	buf   bytes.Buffer
	max   int
	over  bool
	quiet bool // drop what exceeds max without an error (stderr)
}

func (l *limitBuf) Write(p []byte) (int, error) {
	if l.buf.Len()+len(p) > l.max {
		if l.quiet {
			return len(p), nil
		}
		l.over = true
		return 0, errors.New("Ausgabe zu groß")
	}
	return l.buf.Write(p)
}

// stwEnv is the environment of the stw run: a fixed list of variables (no shell, no GIT_*), colors off.
func stwEnv() []string {
	keep := []string{"PATH", "HOME", "USER", "LOGNAME", "TMPDIR", "LANG", "LC_ALL", "LC_CTYPE", "XDG_CONFIG_HOME",
		"XDG_DATA_HOME", "XDG_CACHE_HOME", "GH_TOKEN", "GITHUB_TOKEN", "GH_CONFIG_DIR", "SSH_AUTH_SOCK",
		"HTTPS_PROXY", "HTTP_PROXY", "NO_PROXY", "https_proxy", "http_proxy", "no_proxy"}
	env := []string{"NO_COLOR=1"}
	for _, k := range keep {
		if v, ok := os.LookupEnv(k); ok {
			env = append(env, k+"="+v)
		}
	}
	return env
}

func oneLine(s string, max int) string {
	s = strings.TrimSpace(s)
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		s = s[:i]
	}
	return mask(s, max, true)
}

// runStw runs `stw status --json [--offline]` from PATH (no shell). stw exits 1 and still prints its JSON when a
// repository cannot be read locally; exit1 reports that case so the caller may still use a valid document.
func runStw(parent context.Context, offline bool, workdir string) (out []byte, exit1 bool, err error) {
	path, lerr := exec.LookPath("stw")
	if lerr != nil {
		return nil, false, errors.New("stw nicht im PATH gefunden")
	}
	limit := stwTimeout
	if s, e := strconv.Atoi(os.Getenv("DAY_STW_TIMEOUT_SEC")); e == nil && s > 0 {
		limit = time.Duration(s) * time.Second
	}
	ctx, cancel := context.WithTimeout(parent, limit)
	defer cancel()
	argv := []string{"status", "--json"}
	if offline {
		argv = append(argv, "--offline")
	}
	c := exec.CommandContext(ctx, path, argv...)
	c.Env = stwEnv()
	c.Dir = workdir // stw reads the workspace around its working directory
	ownGroup(c)     // own process group: the limit and signals kill stw's git children too
	so, se := &limitBuf{max: stwMaxBytes}, &limitBuf{max: 64 << 10, quiet: true}
	c.Stdout, c.Stderr = so, se
	c.WaitDelay = 2 * time.Second
	rerr := c.Run()
	if err := context.Cause(parent); err != nil {
		return nil, false, err
	}
	switch {
	case ctx.Err() != nil:
		return nil, false, fmt.Errorf("Zeitlimit von %d s überschritten", int(limit.Seconds()))
	case so.over:
		return nil, false, fmt.Errorf("Ausgabe größer als %d MiB", stwMaxBytes>>20)
	case rerr == nil:
		return so.buf.Bytes(), false, nil
	}
	var ee *exec.ExitError
	if errors.As(rerr, &ee) {
		msg := fmt.Sprintf("stw endete mit Exit %d", ee.ExitCode())
		if l := oneLine(se.buf.String(), textMax); l != "" {
			msg += ": " + l
		}
		return so.buf.Bytes(), ee.ExitCode() == 1, errors.New(msg)
	}
	return nil, false, errors.New("stw nicht ausführbar: " + oneLine(rerr.Error(), textMax))
}

// interruptContext handles signals for the whole command, including the atomic write.
func interruptContext() (context.Context, func()) {
	ctx, cancel := context.WithCancelCause(context.Background())
	sigs := make(chan os.Signal, 1)
	signal.Notify(sigs, os.Interrupt, syscall.SIGTERM, syscall.SIGHUP)
	go func() {
		select {
		case sg := <-sigs:
			cancel(sigErr{sg})
		case <-ctx.Done():
		}
	}()
	return ctx, func() {
		signal.Stop(sigs)
		cancel(nil)
	}
}

func checkInterrupt(ctx context.Context) {
	if err := context.Cause(ctx); err != nil {
		panic(err)
	}
}

// readInterruptibly keeps the command's cleanup on the main goroutine even if an input
// producer stalls in open or read. The worker only reads and publishes to a buffered
// channel; if the underlying OS read cannot be cancelled, process exit ends it.
func readInterruptibly(ctx context.Context, readInput func() ([]byte, error)) ([]byte, error) {
	if ctx.Done() == nil {
		return readInput()
	}
	checkInterrupt(ctx)
	type readResult struct {
		data []byte
		err  error
	}
	done := make(chan readResult, 1)
	go func() {
		data, err := readInput()
		done <- readResult{data, err}
	}()
	select {
	case <-ctx.Done():
		panic(context.Cause(ctx))
	case r := <-done:
		checkInterrupt(ctx)
		return r.data, r.err
	}
}

func readFileContext(ctx context.Context, path string) ([]byte, error) {
	return readInterruptibly(ctx, func() ([]byte, error) { return os.ReadFile(path) })
}

// sigErr: day itself was interrupted; exit code 128+signal, nothing is written.
type sigErr struct{ sig os.Signal }

func (e sigErr) Error() string { return "abgebrochen durch Signal " + e.sig.String() }

func (e sigErr) code() int {
	if n, ok := e.sig.(syscall.Signal); ok {
		return 128 + int(n)
	}
	return 130
}

func readLimited(r io.Reader) ([]byte, error) {
	b, err := io.ReadAll(io.LimitReader(r, stwMaxBytes+1))
	if err == nil && len(b) > stwMaxBytes {
		err = fmt.Errorf("Eingabe größer als %d MiB", stwMaxBytes>>20)
	}
	return b, err
}

// loadStw reads the JSON from the file, from stdin ("-") or from a stw run. A file that cannot be read is a usage
// error (panic die); everything else comes back as an error: stw is not available.
func loadStw(ctx context.Context, a args) (*stwDoc, error) {
	var data []byte
	switch a.file {
	case "-":
		b, err := readInterruptibly(ctx, func() ([]byte, error) { return readLimited(os.Stdin) })
		if err != nil {
			return nil, errors.New("Standardeingabe nicht lesbar: " + oneLine(err.Error(), textMax))
		}
		data = b
	case "":
		out, exit1, err := runStw(ctx, a.offline, filepath.Dir(a.dir))
		if err != nil {
			if exit1 {
				if d, perr := parseStw(out); perr == nil {
					return d, nil
				}
			}
			return nil, err
		}
		data = out
		if a.offline {
			d, err := parseStw(data)
			if err != nil && strings.Contains(err.Error(), "schema_version 1 gelesen") {
				return nil, errors.New("Go-stw liefert offline schema 1; ohne --offline aufrufen")
			}
			return d, err
		}
	default:
		b, err := readInterruptibly(ctx, func() ([]byte, error) {
			f, err := os.Open(a.file)
			if err != nil {
				return nil, err
			}
			defer f.Close()
			return readLimited(f)
		})
		if err != nil {
			panic(die("Eingabedatei nicht lesbar: " + err.Error()))
		}
		data = b
	}
	return parseStw(data)
}

// ---- the board ----

// replaceBlock returns the board text with the lines between the markers (bi/ei are 0-based line indexes of the markers)
// replaced, or, without markers (bi < 0), with a new marked block appended once.
func replaceBlock(lines []string, bi, ei int, block []string, cr bool) string {
	if cr { // keep the line ending of a CRLF board
		nb := make([]string, 0, len(block))
		for _, l := range block {
			nb = append(nb, strings.TrimSuffix(l, "\r")+"\r")
		}
		block = nb
	}
	if bi < 0 {
		for len(lines) > 0 && strings.TrimSpace(lines[len(lines)-1]) == "" {
			lines = lines[:len(lines)-1]
		}
		c := ""
		if cr {
			c = "\r"
		}
		lines = append(append(append(append([]string{}, lines...), c, begin+c), block...), end+c, "")
		return strings.Join(lines, "\n")
	}
	out := append(append(append([]string{}, lines[:bi+1]...), block...), lines[ei:]...)
	return strings.Join(out, "\n")
}

// markStale adds "<stale since> <Zeitpunkt>: <Grund>" to the Stand line of an old block (once: an existing note stays),
// in the active language.
func markStale(block []string, now, reason string) []string {
	out := append([]string{}, block...)
	for i, l := range out {
		if strings.HasPrefix(l, active.w("stw_stand")+" ") {
			if !strings.Contains(l, active.w("stw_stale")) {
				out[i] = strings.TrimSuffix(l, "\r") + active.w("stw_stale") + now + ": " + safe(reason, textMax)
				if strings.HasSuffix(l, "\r") {
					out[i] += "\r"
				}
			}
			break
		}
	}
	return out
}

// writeAtomic writes data next to path (temp file in the same directory, then rename); a symlink is followed.
func writeAtomic(ctx context.Context, path string, data []byte) {
	writeAtomicTmp(ctx, path, data, ".DAYBOARD.md.*.tmp")
}

// writeAtomicTmp is writeAtomic with the temp file name pattern (as for os.CreateTemp) chosen by the caller.
func writeAtomicTmp(ctx context.Context, path string, data []byte, pattern string) {
	checkInterrupt(ctx)
	real := realpath(path)
	mode := os.FileMode(0o644)
	if st, err := os.Stat(real); err == nil {
		mode = st.Mode().Perm()
	}
	tmp, err := os.CreateTemp(filepath.Dir(real), pattern)
	if err != nil {
		panic(die("nicht schreibbar: " + err.Error()))
	}
	defer os.Remove(tmp.Name())
	defer tmp.Close()
	fail := func(err error) {
		panic(die("nicht schreibbar: " + err.Error()))
	}
	if _, err := tmp.Write(data); err != nil {
		fail(err)
	}
	if err := tmp.Chmod(mode); err != nil {
		fail(err)
	}
	if err := tmp.Sync(); err != nil {
		fail(err)
	}
	if err := tmp.Close(); err != nil {
		fail(err)
	}
	checkInterrupt(ctx)
	if err := os.Rename(tmp.Name(), real); err != nil {
		panic(die("nicht schreibbar: " + err.Error()))
	}
	if err := syncDirectory(filepath.Dir(real)); err != nil {
		panic(die(active.w("atomic_dir_sync_failed") + ": " + err.Error()))
	}
}

// overview prints Jetzt/Heute/Wartet auf Owner in short form (the text up to "; Fertig wenn") and the ledger count.
func overview(ctx context.Context, lines []string, dir, today string) {
	sm := sections(lines)
	fmt.Println("Plan (DAYBOARD.md):")
	for i := 0; i < 3; i++ {
		n := active.sec(i)
		se, have := sm[n]
		if !have {
			fmt.Printf("%s: Abschnitt fehlt (%s)\n", n, langHint())
			continue
		}
		var items []string
		for i := se[0]; i < se[1]; i++ {
			if l := lines[i]; strings.HasPrefix(l, "- ") {
				short := l[2:]
				if k := strings.Index(short, active.w("done_when")); k >= 0 {
					short = short[:k]
				}
				items = append(items, mask(short, 110, false))
			}
		}
		if len(items) == 0 {
			fmt.Printf("%s: leer\n", n)
			continue
		}
		fmt.Printf("%s (%d):\n", n, len(items))
		for _, it := range items {
			fmt.Println("  - " + it)
		}
	}
	if _, err := os.Stat(filepath.Join(dir, ledgerFile)); os.IsNotExist(err) {
		fmt.Println("Schuldenbuch: keine " + ledgerFile)
		return
	}
	lf, open, old := checkLedgerContext(ctx, dir, today)
	extra := ""
	if len(lf) > 0 {
		extra = fmt.Sprintf(" (%d ungültige Zeilen, siehe day check)", len(lf))
	}
	fmt.Printf("Schuldenbuch: %d offen, %d älter als %d Tage%s\n", open, len(old), ledgerDays, extra)
}

// boardStructure reads DAYBOARD.md and returns its lines and the marker positions (-1 without markers); a damaged
// marker structure aborts (exit 2).
func boardStructure(ctx context.Context, bp string) (raw string, lines []string, bi, ei int) {
	raw = readTextContext(ctx, bp)
	lines = strings.Split(raw, "\n")
	b, en := findMarkers(lines)
	bi, ei = -1, -1
	if len(b) > 0 || len(en) > 0 {
		if f := markerFindings(b, en); f != nil {
			panic(die("DAYBOARD.md: " + strings.Join(f, "; ") + " (nichts geschrieben)"))
		}
		bi, ei = b[0], en[0]
	}
	return
}

func cmdBriefing(a args) int {
	ctx, stop := interruptContext()
	defer stop()
	bp := filepath.Join(a.dir, "DAYBOARD.md")
	_, bl, _, _ := boardStructure(ctx, bp) // fail fast on a damaged board before stw runs
	if !active.headRe().MatchString(strings.TrimRight(bl[0], "\r")) {
		if o := otherHead(bl[0]); o != "" {
			panic(rejection(wrongBoardLang(o)))
		}
	}
	now := a.date + " " + a.time
	doc, err := loadStw(ctx, a)
	checkInterrupt(ctx)
	// stw may take a while and the coordinator edits the plan meanwhile: read the board again after the run, and again
	// right before the rename if the file changed in between.
	var lines []string
	var block []string
	var failLine, wrote string
	for try := 0; ; try++ {
		var raw string
		var bi, ei int
		raw, lines, bi, ei = boardStructure(ctx, bp)
		block, failLine = nil, ""
		switch {
		case err == nil:
			block = renderStw(doc, now)
		case bi >= 0:
			failLine = "stw status nicht verfügbar: " + safe(err.Error(), textMax)
			if o := otherBlock(lines[bi+1 : ei]); o != "" {
				panic(rejection(blockLangMsg(o)))
			}
			block = markStale(lines[bi+1:ei], now, err.Error())
		default:
			failLine = "stw status nicht verfügbar: " + safe(err.Error(), textMax)
		}
		if block == nil || a.print {
			break
		}
		cr := strings.HasSuffix(lines[0], "\r")
		if bi >= 0 {
			cr = strings.HasSuffix(lines[bi], "\r")
		}
		text := replaceBlock(lines, bi, ei, block, cr)
		if text == raw {
			break
		}
		if now := readTextContext(ctx, bp); now != raw {
			if try >= 2 {
				panic(die("DAYBOARD.md ändert sich laufend, nichts geschrieben"))
			}
			continue
		}
		writeAtomic(ctx, bp, []byte(text))
		wrote = "DAYBOARD.md aktualisiert"
		break
	}
	if wrote == "" {
		checkInterrupt(ctx)
	} else {
		// After the commit point, restore the normal signal disposition. The board
		// has already been written, so a later signal cannot be reported as a rollback.
		stop()
		ctx = context.Background()
	}
	overview(ctx, lines, a.dir, a.date)
	fmt.Println()
	if failLine != "" {
		fmt.Println(failLine)
		fmt.Println()
	}
	for _, l := range block {
		fmt.Println(strings.TrimSuffix(l, "\r"))
	}
	if wrote != "" {
		fmt.Println("\n" + wrote)
	}
	return 0
}

// otherBlock returns the code of another language whose block heading is the first non-empty line of the block.
func otherBlock(block []string) string {
	for _, l := range block {
		if t := strings.TrimRight(l, "\r"); t != "" {
			for _, code := range knownLangs() {
				if code != active.code && catalogs[code].w("stw_heading") == t {
					return code
				}
			}
			return ""
		}
	}
	return ""
}

func blockLangMsg(other string) string {
	return fmt.Sprintf("Fakten-Block ist in Sprache %s (`%s`), aktiv ist %s (erwartet `%s`); %s", other, catalogs[other].w("stw_heading"), active.code, active.w("stw_heading"), langHint())
}
