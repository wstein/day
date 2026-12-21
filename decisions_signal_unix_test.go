//go:build !windows

package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

func TestAddSignalReleasesOwnedLock(t *testing.T) {
	for _, sig := range []syscall.Signal{syscall.SIGTERM, syscall.SIGINT} {
		t.Run(sig.String(), func(t *testing.T) {
			_, dir := decWS(t, decBase)
			reg := filepath.Join(dir, decisionsFile)
			if err := os.Remove(reg); err != nil {
				t.Fatal(err)
			}
			if err := syscall.Mkfifo(reg, 0600); err != nil {
				t.Fatal(err)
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
			lock := filepath.Join(dir, decLockFile)
			deadline := time.Now().Add(5 * time.Second)
			// Opening the writer succeeds only once the command holds the lock and reads the register.
			var fd int
			for {
				var err error
				fd, err = syscall.Open(reg, syscall.O_WRONLY|syscall.O_NONBLOCK, 0)
				if err == nil {
					break
				}
				if err != syscall.ENXIO || time.Now().After(deadline) {
					t.Fatalf("waiting for register reader: %v", err)
				}
				time.Sleep(10 * time.Millisecond)
			}
			writer := os.NewFile(uintptr(fd), reg)
			defer writer.Close()
			if !exists(lock) {
				t.Fatal("command did not acquire the lock")
			}
			if err := cmd.Process.Signal(sig); err != nil {
				t.Fatal(err)
			}
			// Let the signal handler run while the reader is still blocked, then finish the read.
			time.Sleep(100 * time.Millisecond)
			if _, err := writer.WriteString(decBase); err != nil {
				t.Fatal(err)
			}
			if err := writer.Close(); err != nil {
				t.Fatal(err)
			}
			select {
			case err := <-done:
				finished = true
				ee, ok := err.(*exec.ExitError)
				if !ok || ee.ExitCode() != 128+int(sig) || !strings.Contains(stderr.String(), "nichts geschrieben") {
					t.Fatalf("signal: %v, stderr=%q", err, stderr.String())
				}
			case <-time.After(5 * time.Second):
				t.Fatal("interrupted add did not exit")
			}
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
		})
	}
}
