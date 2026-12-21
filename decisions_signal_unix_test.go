//go:build !windows

package main

import (
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

func TestAddSignalLockCleanup(t *testing.T) {
	for _, sig := range []syscall.Signal{syscall.SIGTERM, syscall.SIGINT} {
		for _, owner := range []string{"own", "foreign"} {
			t.Run(owner+"/"+sig.String(), func(t *testing.T) {
				_, dir := decWS(t, decBase)
				reg := filepath.Join(dir, decisionsFile)
				lock := filepath.Join(dir, decLockFile)
				fifo := reg
				if owner == "own" {
					if err := os.Remove(reg); err != nil {
						t.Fatal(err)
					}
				} else {
					fifo = lock
				}
				if err := syscall.Mkfifo(fifo, 0600); err != nil {
					t.Fatal(err)
				}
				if owner == "foreign" {
					old := time.Now().Add(-time.Minute)
					if err := os.Chtimes(lock, old, old); err != nil {
						t.Fatal(err)
					}
				}
				args := append([]string{"-test.run=TestHelperProcess", "--"}, addArgs(dir, nil)...)
				cmd := exec.Command(os.Args[0], args...)
				cmd.Env = append(os.Environ(), "DAY_HELPER=1", "DAY_DIR=")
				var stderr strings.Builder
				cmd.Stderr = &stderr
				if err := cmd.Start(); err != nil {
					t.Fatal(err)
				}
				done := make(chan error, 1)
				go func() { done <- cmd.Wait() }()
				finished := false
				t.Cleanup(func() {
					if !finished {
						cmd.Process.Kill()
						<-done
					}
				})
				writer := waitForFIFOReader(t, fifo)
				defer writer.Close()
				if !exists(lock) {
					t.Fatal("expected lock before signal")
				}
				if err := cmd.Process.Signal(sig); err != nil {
					t.Fatal(err)
				}
				// Keep the FIFO writer open while waiting for the interrupted command.
				select {
				case err := <-done:
					finished = true
					ee, ok := err.(*exec.ExitError)
					if !ok || ee.ExitCode() != 128+int(sig) || !strings.Contains(stderr.String(), "nichts geschrieben") {
						t.Fatalf("signal: %v, stderr=%q", err, stderr.String())
					}
				case <-time.After(2 * time.Second):
					t.Fatal("interrupted add did not exit while input stayed open")
				}
				if owner == "own" {
					if exists(lock) {
						t.Fatal("owned lock left behind")
					}
					st, err := os.Stat(reg)
					if err != nil {
						t.Fatal(err)
					}
					if st.Mode()&os.ModeNamedPipe == 0 {
						t.Fatal("interrupted add modified the register")
					}
				} else {
					st, err := os.Stat(lock)
					if err != nil || st.Mode()&os.ModeNamedPipe == 0 {
						t.Fatal("foreign lock changed")
					}
					if readFile(t, reg) != decBase {
						t.Fatal("interrupted add modified the register")
					}
				}
			})
		}
	}
}

// Opening the FIFO writer succeeds only after the command reaches its read.
func waitForFIFOReader(t *testing.T, path string) *os.File {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for {
		fd, err := syscall.Open(path, syscall.O_WRONLY|syscall.O_NONBLOCK, 0)
		if err == nil {
			return os.NewFile(uintptr(fd), path)
		}
		if err != syscall.ENXIO || time.Now().After(deadline) {
			t.Fatalf("waiting for FIFO reader: %v", err)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func TestBriefingSignalInterruptsInput(t *testing.T) {
	for _, sig := range []syscall.Signal{syscall.SIGTERM, syscall.SIGINT, syscall.SIGHUP} {
		for _, input := range []string{"stdin", "file", "board", "ledger"} {
			t.Run(input+"/"+sig.String(), func(t *testing.T) {
				_, dir := decWS(t, decBase)
				board := filepath.Join(dir, "DAYBOARD.md")
				before := readFile(t, board)
				file := "-"
				var fifo string
				if input == "file" {
					fifo = filepath.Join(dir, "input.json")
					file = fifo
				}
				if input == "board" {
					fifo = board
					if err := os.Remove(board); err != nil {
						t.Fatal(err)
					}
				}
				if input == "ledger" {
					fifo = filepath.Join(dir, ledgerFile)
					file = filepath.Join(dir, "input.json")
					if err := os.WriteFile(file, []byte(`{"schema_version":2,"command":"status","summary":{},"repos":[]}`), 0644); err != nil {
						t.Fatal(err)
					}
				}
				if fifo != "" {
					if err := syscall.Mkfifo(fifo, 0600); err != nil {
						t.Fatal(err)
					}
				}
				args := []string{"-test.run=TestHelperProcess", "--", "briefing", file, "--dir", dir, "--date", "2026-12-21"}
				if input == "ledger" {
					args = append(args, "--print")
				}
				cmd := exec.Command(os.Args[0], args...)
				cmd.Env = append(os.Environ(), "DAY_HELPER=1", "DAY_DIR=")
				var stderr strings.Builder
				cmd.Stderr = &stderr
				var stdin io.WriteCloser
				if input == "stdin" {
					var err error
					stdin, err = cmd.StdinPipe()
					if err != nil {
						t.Fatal(err)
					}
					defer stdin.Close()
				}
				if err := cmd.Start(); err != nil {
					t.Fatal(err)
				}
				done := make(chan error, 1)
				go func() { done <- cmd.Wait() }()
				finished := false
				t.Cleanup(func() {
					if !finished {
						cmd.Process.Kill()
						<-done
					}
				})
				if input == "stdin" {
					// Fill more than a pipe buffer, proving that the command reached its read. Keep stdin open afterwards.
					ready := make(chan error, 1)
					go func() { _, err := io.WriteString(stdin, strings.Repeat(" ", 2<<20)); ready <- err }()
					select {
					case err := <-ready:
						if err != nil {
							t.Fatal(err)
						}
					case <-time.After(5 * time.Second):
						t.Fatal("waiting for stdin reader")
					}
				} else {
					writer := waitForFIFOReader(t, fifo)
					defer writer.Close()
				}
				if err := cmd.Process.Signal(sig); err != nil {
					t.Fatal(err)
				}
				select {
				case err := <-done:
					finished = true
					ee, ok := err.(*exec.ExitError)
					if !ok || ee.ExitCode() != 128+int(sig) || !strings.Contains(stderr.String(), "nichts geschrieben") {
						t.Fatalf("signal: %v stderr=%q", err, stderr.String())
					}
				case <-time.After(2 * time.Second):
					t.Fatal("interrupted briefing did not exit while input stayed open")
				}
				if input == "board" {
					st, err := os.Stat(board)
					if err != nil {
						t.Fatal(err)
					}
					if st.Mode()&os.ModeNamedPipe == 0 {
						t.Fatal("board was replaced")
					}
				} else if readFile(t, board) != before {
					t.Fatal("board changed")
				}
			})
		}
	}
}
