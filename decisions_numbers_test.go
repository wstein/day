package main

import (
	"fmt"
	"path/filepath"
	"strings"
	"testing"
)

// numberRows returns the rows of 2026-11-18 with the numbers from 1 to n, as the register writes them.
func numberRows(n int) string {
	var b strings.Builder
	for i := 1; i <= n; i++ {
		b.WriteString(numberRow(fmt.Sprintf("%02d", i)))
	}
	return b.String()
}

func numberRow(nn string) string {
	return "- D-20261118-" + nn + " | 2026-11-18 | owner | decided | day | - | N. | chat 2026-11-18\n"
}

func registerFindings(t *testing.T, ws, dir, register string) []string {
	t.Helper()
	_, findings := checkDecisionsText(register, ws, filepath.Join(ws, "chartroom", "notes"), "2026-11-18")
	return findings
}

func TestNumbersGoOnPast99(t *testing.T) {
	_, dir := decWS(t, decBase+numberRows(97))
	reg := filepath.Join(dir, decisionsFile)
	for _, id := range []string{"D-20261118-98", "D-20261118-99", "D-20261118-100", "D-20261118-101"} {
		rc, out, errOut := runDayOut(t, t.TempDir(), nil, addArgs(dir, nil)...)
		if rc != 0 || !strings.HasSuffix(readFile(t, reg), "- "+id+" | 2026-11-18 | owner | decided | day | - | Neu. | chat 2026-11-18\n") {
			t.Fatalf("%s: rc %d, out %q, err %q", id, rc, out, errOut)
		}
	}
	// read back: a three digit number is replaced, and its successor replaces it
	rc, out, errOut := supersede(t, dir, "D-20261118-100", nil)
	got := readFile(t, reg)
	if rc != 0 || !strings.Contains(got, "- D-20261118-100 | 2026-11-18 | owner | superseded | day | - | Neu; ersetzt durch D-20261118-102. |") ||
		!strings.HasSuffix(got, "- D-20261118-102 | 2026-11-18 | owner | decided | day | D-20261118-100 | Neu. | chat 2026-11-18\n") {
		t.Fatalf("supersede: rc %d, out %q, err %q", rc, out, errOut)
	}
}

func TestNumbersOfThreeDigitsInTheRegister(t *testing.T) {
	ws, dir := decWS(t, decBase)
	good := decBase + numberRows(101)
	if f := registerFindings(t, ws, dir, good); len(f) != 0 {
		t.Fatalf("findings: %v", f)
	}
	for name, register := range map[string]string{
		"100 before 99":  decBase + numberRows(98) + numberRow("100") + numberRow("99"),
		"a leading zero": decBase + numberRows(4) + numberRow("005"),
		"four digits":    decBase + numberRows(4) + numberRow("1000"),
		"a gap":          decBase + numberRows(99) + numberRow("101"),
	} {
		if f := registerFindings(t, ws, dir, register); len(f) == 0 {
			t.Errorf("%s: no finding", name)
		}
	}
}

func TestNoNumberAfter999(t *testing.T) {
	_, dir := decWS(t, decBase+numberRows(999))
	rc, _, errOut := runDayOut(t, t.TempDir(), nil, addArgs(dir, nil)...)
	if rc == 0 || !strings.Contains(errOut, "mehr als 999") {
		t.Fatalf("rc %d, err %q", rc, errOut)
	}
}
