package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

const fenceDay = "2026-11-04"

// fenceBoard is a board with body below "Wartet auf Owner" (wait) and below "Erledigt heute" (done).
func fenceBoard(wait, done string) string {
	return "# Dayboard (Stand " + fenceDay + ")\n\n## Jetzt\n\n## Heute\n\n## Wartet auf Owner\n\n" + wait +
		"\n## Geparkt\n\n## Erledigt heute\n\n" + done + "\n" + begin + "\n" + end + "\n"
}

func dayOut(t *testing.T, board string, args ...string) (int, string, string) {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "DAYBOARD.md"), []byte(board), 0o644); err != nil {
		t.Fatal(err)
	}
	c := exec.Command(os.Args[0], append([]string{"-test.run=TestHelperProcess", "--"}, append(args, "--dir", dir)...)...)
	c.Env = append(os.Environ(), "DAY_HELPER=1")
	out, err := c.CombinedOutput()
	rc := 0
	if ee, ok := err.(*exec.ExitError); ok {
		rc = ee.ExitCode()
	} else if err != nil {
		t.Fatal(err)
	}
	return rc, string(out), dir
}

func TestCheckFencedBlock(t *testing.T) {
	const e = "- warten.\n"
	for name, body := range map[string]string{
		"blank line before":  e + "\n  ```sh\n  ./demo\n  ```\n",
		"directly":           e + "  ```\n  ./demo\n  ```\n",
		"blank lines inside": e + "\n  ```sh\n  a\n\n\n  - b\n    c\n  ```\n\n- zwei.\n",
		"tildes":             e + "  ~~~\n  ```\n  ~~~\n",
		"longer close":       e + "   ```\n  x\n  ````  \n",
		"crlf":               e + "\r\n  ```sh\r\n  a\r\n  ```\r\n",
		"not counted":        "- 1\n  ```\n  - x\n  - y\n  - z\n  - u\n  - v\n  ```\n",
	} {
		if rc, out, _ := dayOut(t, fenceBoard(body, ""), "check", "--date", fenceDay); rc != 0 {
			t.Errorf("%s: rc=%d\n%s", name, rc, out)
		}
	}
}

func TestCheckFencedBlockStaysStrict(t *testing.T) {
	const notOne, open = "ist kein einzeiliger Eintrag", "Codeblock ist nicht geschlossen"
	for name, c := range map[string]struct{ body, want string }{
		"no entry above":       {"  ```\n  a\n  ```\n", "Zeile 9 " + notOne},
		"unindented fence":     {"- a\n```\n", "Zeile 10 " + notOne},
		"one space":            {"- a\n ```\n ```\n", "Zeile 10 " + notOne},
		"six spaces":           {"- a\n      ```\n      ```\n", "Zeile 10 " + notOne},
		"second block":         {"- a\n  ```\n  ```\n  ```\n  ```\n", "Zeile 12 " + notOne},
		"continuation":         {"- a\n  more\n", "Zeile 10 " + notOne},
		"text after block":     {"- a\n  ```\n  ```\n  more\n", "Zeile 12 " + notOne},
		"backtick in info":     {"- a\n  ```x`\n", "Zeile 10 " + notOne},
		"unclosed":             {"- a\n\n  ```sh\n  ./demo\n", "Zeile 11: " + open},
		"short close":          {"- a\n  ````\n  ```\n", "Zeile 10: " + open},
		"other close":          {"- a\n  ```\n  ~~~\n", "Zeile 10: " + open},
		"unindented content":   {"- a\n  ```\nx\n  ```\n", "Zeile 10: " + open},
		"long entry unchanged": {"- " + strings.Repeat("x", maxLen) + "\n  ```\n  ```\n", "Zeichen (max"},
	} {
		rc, out, _ := dayOut(t, fenceBoard(c.body, ""), "check", "--date", fenceDay)
		if rc != 1 || !strings.Contains(out, c.want) {
			t.Errorf("%s: rc=%d, want %q in\n%s", name, rc, c.want, out)
		}
	}
}

// An unclosed block is one finding: its lines are not reported again, the line after it is judged on its own.
func TestCheckFencedBlockOneFinding(t *testing.T) {
	const open = "Wartet auf Owner: Zeile 10: Codeblock ist nicht geschlossen\n"
	long := "  " + strings.Repeat("x", maxLen)
	for name, c := range map[string]struct{ body, want string }{
		"long block line":        {"- a\n  ```\n" + long + "\n  ```\n", "Wartet auf Owner: Zeile 11 hat 242 Zeichen (max 240)\n"},
		"swallowed lines":        {"- a\n  ```\n  x\n\n  y\n", open},
		"entry with block":       {"- a\n  ```\n- b\n  ```\n  ```\n", open},
		"close indented too far": {"- a\n  ```\n      ```\n", open},
	} {
		if rc, out, _ := dayOut(t, fenceBoard(c.body, ""), "check", "--date", fenceDay); rc != 1 || out != c.want {
			t.Errorf("%s: rc=%d, want %q, got %q", name, rc, c.want, out)
		}
	}
}

func TestRolloverCarriesFencedBlock(t *testing.T) {
	block := "- eins.\n\n  ```sh\n  a\n\n  b\n  ```\n"
	rc, out, dir := dayOut(t, fenceBoard("", block+"\n- zwei.\n"), "rollover", "--date", "2026-11-05")
	if rc != 0 {
		t.Fatalf("rc=%d\n%s", rc, out)
	}
	if log := readFile(t, filepath.Join(dir, "LOGBOOK.md")); !strings.HasSuffix(log, "## "+fenceDay+"\n"+block+"- zwei.\n") {
		t.Fatalf("logbook:\n%q", log)
	}
	want := strings.Replace(fenceBoard("", ""), "heute\n\n\n", "heute\n\n", 1)
	want = strings.Replace(want, fenceDay, "2026-11-05", 1)
	if got := readFile(t, filepath.Join(dir, "DAYBOARD.md")); got != want {
		t.Fatalf("board:\n%q\nwant\n%q", got, want)
	}
}

func TestRolloverRefusesUnclosedFence(t *testing.T) {
	board := fenceBoard("", "- eins.\n  ```\n  a\n\n  b\n")
	rc, out, dir := dayOut(t, board, "rollover", "--date", "2026-11-05")
	if rc != 1 || !strings.Contains(out, "Codeblock ist nicht geschlossen") {
		t.Fatalf("rc=%d\n%s", rc, out)
	}
	if readFile(t, filepath.Join(dir, "DAYBOARD.md")) != board || exists(filepath.Join(dir, "LOGBOOK.md")) {
		t.Fatal("files changed")
	}
}
