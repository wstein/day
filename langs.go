// langs: the language catalog. Every word of the files (section names, head line, headings, notes, phrases) comes from
// lang/<code>.json (embedded). A file is in exactly ONE language, the active one; there is no detection and no fallback.
// The active language is chosen by --lang, then $DAY_LANG, then <dayboard>/.day-lang, then "en".
package main

import (
	"embed"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

//go:embed lang/*.json
var langFS embed.FS

const (
	defaultLang = "en"
	langFile    = ".day-lang"
)

// langKeys is the key set that every catalog must have.
var langKeys = []string{
	"sec_now", "sec_today", "sec_waiting", "sec_parked", "sec_done",
	"head_word", "board_rules", "board_limits", "done_when",
	"logbook_title", "logbook_note", "backlog_rules", "ledger_title", "decisions_title", "superseded_by", "atomic_dir_sync_failed",
	"stw_heading", "stw_stand", "stw_source", "stw_counts", "stw_no_counts", "stw_attention", "stw_actions", "stw_notes_derived", "stw_notes", "stw_none", "stw_more", "stw_sum_ok", "stw_sum_att", "stw_no_github", "stw_missing", "stw_stale", "stw_prs_not_read", "stw_issues_not_read", "stw_rejected_path", "stw_summary", "stw_all",
}

// secKeys are the catalog keys of the five board sections, in board order.
var secKeys = langKeys[:5]

// limitByKey: maximum entries of the limited sections.
var limitByKey = map[string]int{"sec_now": 1, "sec_today": 3, "sec_waiting": 5}

type catalog struct {
	code string
	m    map[string]string
}

func (c *catalog) w(key string) string { return c.m[key] }

// sec is the name of the i-th section (board order) in this language.
func (c *catalog) sec(i int) string { return c.m[secKeys[i]] }

func (c *catalog) headRe() *regexp.Regexp {
	return regexp.MustCompile(`^# Dayboard \(` + regexp.QuoteMeta(c.m["head_word"]) + ` (\d{4}-\d{2}-\d{2})\)$`)
}

func (c *catalog) headLine(day string) string {
	return "# Dayboard (" + c.m["head_word"] + " " + day + ")"
}

func (c *catalog) dateFmt() string {
	if c.code == "de" {
		return "JJJJ-MM-TT"
	}
	return "YYYY-MM-DD"
}

func (c *catalog) template(day string) string {
	var b strings.Builder
	for i := range secKeys {
		fmt.Fprintf(&b, "\n## %s\n", c.sec(i))
	}
	return fmt.Sprintf("%s\n\n%s\n%s\n%s\n%s\n%s\n", c.headLine(day), c.m["board_rules"], c.m["board_limits"], b.String(), begin, end)
}

func (c *catalog) logbook() string { return c.m["logbook_title"] + "\n\n" + c.m["logbook_note"] + "\n" }

func (c *catalog) backlog() string {
	return "# Backlog\n\n" + c.m["backlog_rules"] + "\n\n## Next\n\n## Later\n\n## Ideas\n"
}

var catalogs = loadCatalogs()

// active is the catalog of the current run; run() sets it before any command.
var active = catalogs[defaultLang]

func loadCatalogs() map[string]*catalog {
	out := map[string]*catalog{}
	ents, err := langFS.ReadDir("lang")
	if err != nil {
		panic(err)
	}
	for _, e := range ents {
		b, err := langFS.ReadFile("lang/" + e.Name())
		if err != nil {
			panic(err)
		}
		m := map[string]string{}
		if err := json.Unmarshal(b, &m); err != nil {
			panic(fmt.Sprintf("lang/%s: %v", e.Name(), err))
		}
		code := strings.TrimSuffix(e.Name(), ".json")
		out[code] = &catalog{code, m}
	}
	return out
}

func knownLangs() []string {
	var l []string
	for c := range catalogs {
		l = append(l, c)
	}
	sort.Strings(l)
	return l
}

// resolveLang applies the precedence flag, $DAY_LANG, <dir>/.day-lang, "en" and returns the catalog and where the
// choice came from. An unknown code is an error that lists the known languages.
func resolveLang(flag, dir string) (*catalog, string) {
	code, src := flag, "--lang"
	if code == "" {
		code, src = strings.TrimSpace(os.Getenv("DAY_LANG")), "DAY_LANG"
	}
	if code == "" {
		if b, err := os.ReadFile(filepath.Join(dir, langFile)); err == nil {
			code, src = strings.TrimSpace(strings.TrimPrefix(string(b), "\ufeff")), langFile
		}
	}
	if code == "" {
		code, src = defaultLang, "default"
	}
	c, ok := catalogs[code]
	if !ok {
		panic(die(fmt.Sprintf("unbekannte Sprache `%s` (%s); bekannt: %s", code, src, strings.Join(knownLangs(), ", "))))
	}
	return c, src
}

// langHint is appended to findings that may come from a wrong language choice.
func langHint() string {
	return fmt.Sprintf("Sprache %s; per --lang, DAY_LANG oder %s wählen", active.code, langFile)
}

// otherHead returns the code of another language whose head line matches line ("" when none).
func otherHead(line string) string {
	line = strings.TrimRight(line, "\r")
	for _, code := range knownLangs() {
		if code != active.code && catalogs[code].headRe().MatchString(line) {
			return code
		}
	}
	return ""
}

// otherTitle returns the code of another language whose title for key (ledger_title, decisions_title) is the line.
func otherTitle(line, key string) string {
	line = strings.TrimRight(line, "\r")
	for _, code := range knownLangs() {
		if code != active.code && catalogs[code].m[key] == line {
			return code
		}
	}
	return ""
}

// rejection is a refusal (exit 1) by a command that reads or writes a file in another language than the active one.
type rejection string

func wrongBoardLang(code string) string {
	return fmt.Sprintf("DAYBOARD.md ist in Sprache %s, aktiv ist %s (erwartet `%s`); %s", code, active.code, active.headLine(active.dateFmt()), langHint())
}

// logbookLang returns the code of another language when the title of dir/LOGBOOK.md is that language's logbook title.
func logbookLang(dir string) string {
	b, err := os.ReadFile(filepath.Join(dir, "LOGBOOK.md"))
	if err != nil {
		return ""
	}
	first, _, _ := strings.Cut(strings.TrimPrefix(string(b), "\ufeff"), "\n")
	return otherTitle(first, "logbook_title")
}

func logbookLangMsg(other string) string {
	return fmt.Sprintf("LOGBOOK.md: Überschrift ist in Sprache %s, erwartet `%s` (%s)", other, active.w("logbook_title"), langHint())
}

// fileLangFindings reports LOGBOOK.md and BACKLOG.md of another language (title of the logbook, rules line of the backlog).
func fileLangFindings(dir string) (f []string) {
	if o := logbookLang(dir); o != "" {
		f = append(f, logbookLangMsg(o))
	}
	if b, err := os.ReadFile(filepath.Join(dir, "BACKLOG.md")); err == nil {
		for _, l := range strings.Split(strings.ReplaceAll(string(b), "\r", ""), "\n") {
			for _, code := range knownLangs() {
				if code != active.code && l == catalogs[code].w("backlog_rules") {
					return append(f, fmt.Sprintf("BACKLOG.md: Regelzeile ist in Sprache %s, erwartet `%s` (%s)", code, active.w("backlog_rules"), langHint()))
				}
			}
		}
	}
	return f
}
