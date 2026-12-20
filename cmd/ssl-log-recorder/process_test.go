package main

import (
	"bytes"
	"context"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"github.com/RoboCup-SSL/ssl-go-tools/pkg/persistence"
)

// Invoke the real CLI path in a child so signal delivery and final file names
// are observed from another process, including an uncatchable interruption.
func TestRecorderChild(t *testing.T) {
	if os.Getenv("SSL_RECORDER_TEST_CHILD") != "1" {
		return
	}
	for i, v := range os.Args {
		if v == "--" {
			os.Args = append([]string{os.Args[0]}, os.Args[i+1:]...)
			main()
			return
		}
	}
	t.Fatal("missing recorder arguments")
}

func TestRecorderProcess(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Unix interrupt signal test")
	}
	for _, kill := range []bool{false, true} {
		name := "graceful"
		if kill {
			name = "forced"
		}
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			bind := func() *net.UDPConn {
				c, e := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
				requireOK(t, e)
				return c
			}
			a, b := bind(), bind()
			oa, fa := a.LocalAddr().String(), b.LocalAddr().String()
			requireOK(t, a.Close())
			requireOK(t, b.Close())
			ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
			defer cancel()
			cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestRecorderChild$", "--", "-vision-legacy-enabled=false", "-vision-tracker-enabled=false", "-referee-enabled=false", "-vision-address", oa, "-feedback-address", fa, "-output-dir", dir)
			cmd.Env = append(os.Environ(), "SSL_RECORDER_TEST_CHILD=1")
			out, e := os.Create(filepath.Join(dir, "console"))
			requireOK(t, e)
			defer out.Close()
			cmd.Stdout = out
			cmd.Stderr = out
			requireOK(t, cmd.Start())
			defer func() {
				if cmd.ProcessState == nil {
					_ = cmd.Process.Kill()
					_ = cmd.Wait()
				}
			}()
			until := func(f func() bool) {
				t.Helper()
				for !f() {
					select {
					case <-ctx.Done():
						t.Fatalf("timed out: %s", readFile(t, out.Name()))
					case <-time.After(10 * time.Millisecond):
					}
				}
			}
			until(func() bool { return bytes.Contains(readFile(t, out.Name()), []byte("Listening on vision (")) })
			for _, dst := range []string{oa, fa} {
				c, e := net.Dial("udp4", dst)
				requireOK(t, e)
				_, e = c.Write([]byte(dst))
				requireOK(t, e)
				requireOK(t, c.Close())
			}
			until(func() bool {
				return bytes.Contains(readFile(t, out.Name()), []byte("feedback:       1")) && bytes.Contains(readFile(t, out.Name()), []byte("vision:       1"))
			})
			if kill {
				requireOK(t, cmd.Process.Kill())
				if cmd.Wait() == nil {
					t.Fatal("kill succeeded normally")
				}
			} else {
				requireOK(t, cmd.Process.Signal(os.Interrupt))
				requireOK(t, cmd.Wait())
			}
			finals, _ := filepath.Glob(filepath.Join(dir, "*.log.gz"))
			partials, _ := filepath.Glob(filepath.Join(dir, "*.partial"))
			sides, _ := filepath.Glob(filepath.Join(dir, "*.feedback"))
			if kill {
				if len(finals) != 0 || len(sides) != 0 || len(partials) != 2 {
					t.Fatal(finals, sides, partials)
				}
				return
			}
			if len(finals) != 1 || len(sides) != 1 || len(partials) != 0 {
				t.Fatal(finals, sides, partials)
			}
			rr, e := persistence.NewReader(finals[0])
			requireOK(t, e)
			defer rr.Close()
			m, e := rr.ReadMessage()
			requireOK(t, e)
			if string(m.Message) != oa || rr.HasMessage() {
				t.Fatal("official stream incorrect")
			}
		})
	}
}
