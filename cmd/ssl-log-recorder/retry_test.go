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

func TestOfficialInputRecoversWithoutStoppingRecording(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Unix interrupt signal test")
	}
	bind := func() *net.UDPConn {
		c, e := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
		requireOK(t, e)
		return c
	}
	good, occupied := bind(), bind()
	defer occupied.Close()
	vision, ref := good.LocalAddr().String(), occupied.LocalAddr().String()
	requireOK(t, good.Close())

	dir := t.TempDir()
	ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestRecorderChild$", "--", "-feedback-enabled=false", "-vision-legacy-enabled=false", "-vision-tracker-enabled=false", "-vision-address", vision, "-referee-address", ref, "-output-dir", dir)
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
	wait := func(want string) {
		t.Helper()
		for !bytes.Contains(readFile(t, out.Name()), []byte(want)) {
			select {
			case <-ctx.Done():
				t.Fatalf("waiting for %q: %s", want, readFile(t, out.Name()))
			case <-time.After(10 * time.Millisecond):
			}
		}
	}
	send := func(dst, payload string) {
		c, e := net.Dial("udp4", dst)
		requireOK(t, e)
		_, e = c.Write([]byte(payload))
		requireOK(t, e)
		requireOK(t, c.Close())
	}

	wait("Official input referee unavailable, retrying")
	wait("Listening on vision (")
	send(vision, "while referee unavailable")
	wait("vision:       1")
	requireOK(t, occupied.Close())
	wait("Listening on referee (")
	send(ref, "after referee recovered")
	wait("referee:       1")
	requireOK(t, cmd.Process.Signal(os.Interrupt))
	requireOK(t, cmd.Wait())
	logs, e := filepath.Glob(filepath.Join(dir, "*.log.gz"))
	requireOK(t, e)
	sides, e := filepath.Glob(filepath.Join(dir, "*.feedback"))
	requireOK(t, e)
	if len(logs) != 1 || len(sides) != 0 {
		t.Fatal(logs, sides)
	}
	reader, e := persistence.NewReader(logs[0])
	requireOK(t, e)
	defer reader.Close()
	for _, want := range []struct {
		payload string
		id      persistence.MessageId
	}{{"while referee unavailable", persistence.MessageSslVision2014}, {"after referee recovered", persistence.MessageSslRefbox2013}} {
		m, e := reader.ReadMessage()
		requireOK(t, e)
		if string(m.Message) != want.payload || m.MessageType.Id != want.id {
			t.Fatal(m, want)
		}
	}
	if reader.HasMessage() {
		t.Fatal("unexpected record")
	}
}
