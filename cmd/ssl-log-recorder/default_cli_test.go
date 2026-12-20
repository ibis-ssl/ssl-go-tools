//go:build linux

package main

import (
	"bytes"
	"context"
	"encoding/binary"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/RoboCup-SSL/ssl-go-tools/pkg/persistence"
	"golang.org/x/net/ipv4"
)

// Run only in the isolated CI network namespace which owns the two CM4 IPs.
// Neither a hardware robot nor the host network is contacted.
func TestNoArgumentsRecordsBothStreams(t *testing.T) {
	bin := os.Getenv("SSL_RECORDER_ISOLATED_TEST_BINARY")
	if bin == "" {
		t.Skip("needs isolated CM4 and multicast routes; see recorder-test.yml")
	}
	for _, mode := range []string{"real", "sim"} {
		t.Run(mode, func(t *testing.T) { testCM4Recording(t, bin, mode) })
	}
}

func testCM4Recording(t *testing.T, bin, mode string) {
	dir := t.TempDir()
	ip0, ip10 := net.IPv4(192, 168, 20, 100), net.IPv4(192, 168, 20, 110)
	listen := func(ip net.IP, port int) *net.UDPConn {
		t.Helper()
		c, err := net.ListenUDP("udp4", &net.UDPAddr{IP: ip, Port: port})
		requireOK(t, err)
		t.Cleanup(func() { c.Close() })
		return c
	}
	port10 := 12360
	var args []string
	if mode == "sim" {
		ip0, ip10 = net.IPv4(127, 0, 0, 1), net.IPv4(127, 0, 0, 1)
		port10 += 10
		config := filepath.Join(dir, "feedback.json")
		requireOK(t, os.WriteFile(config, []byte(`{"transport":"subscribe_sim","base_address":"127.0.0.1:12360"}`), 0600))
		args = []string{"-feedback-config", config}
	}
	robot0, robot10 := listen(ip0, 12360), listen(ip10, port10)
	// A CM4 does not promise to send feedback from its subscription port.
	reply0, reply10 := listen(ip0, 0), listen(ip10, 0)
	tx := listen(net.IPv4(127, 0, 0, 1), 0)
	lo, err := net.InterfaceByName("lo")
	requireOK(t, err)
	multicast := ipv4.NewPacketConn(tx)
	requireOK(t, multicast.SetMulticastInterface(lo))
	requireOK(t, multicast.SetMulticastLoopback(true))
	requireOK(t, multicast.SetMulticastTTL(0))

	ctx, cancel := context.WithTimeout(context.Background(), 18*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, bin, args...)
	cmd.Dir = dir
	console, err := os.Create(filepath.Join(dir, "console"))
	requireOK(t, err)
	defer console.Close()
	cmd.Stdout, cmd.Stderr = console, console
	requireOK(t, cmd.Start())
	defer func() {
		if cmd.ProcessState == nil {
			_ = cmd.Process.Kill()
			_ = cmd.Wait()
		}
	}()
	wait := func(want string) {
		t.Helper()
		for !bytes.Contains(readFile(t, console.Name()), []byte(want)) {
			select {
			case <-ctx.Done():
				t.Fatalf("waiting for %q: %s", want, readFile(t, console.Name()))
			case <-time.After(10 * time.Millisecond):
			}
		}
	}
	lease := func(c *net.UDPConn, release bool) *net.UDPAddr {
		t.Helper()
		requireOK(t, c.SetReadDeadline(time.Now().Add(4*time.Second)))
		for {
			var b [32]byte
			n, addr, err := c.ReadFromUDP(b[:])
			requireOK(t, err)
			switch {
			case bytes.Equal(b[:n], []byte{0xab, 0x5b, 0x2a, 1, 5, 0}):
				if !release {
					return addr
				}
			case release && bytes.Equal(b[:n], []byte{0xab, 0x5b, 0x6b, 1, 0, 0}):
				return addr
			default:
				t.Fatalf("invalid lease %x", b[:n])
			}
		}
	}

	addr0, addr10 := lease(robot0, false), lease(robot10, false)
	if addr0.Port == addr10.Port || lease(robot0, false).String() != addr0.String() {
		t.Fatal("expected separate reply sockets and renewal on the same socket")
	}
	wait("Listening on vision (")
	if mode == "real" {
		// Only the two simulated hardware IPs have routes in this namespace.
		wait("Feedback input feedback:cm4-feed-1 unavailable, retrying")
	}
	send := func(c *net.UDPConn, dst *net.UDPAddr, b []byte) {
		t.Helper()
		_, err := c.WriteToUDP(b, dst)
		requireOK(t, err)
	}
	begin := time.Now().UnixNano()
	send(tx, &net.UDPAddr{IP: net.IPv4(224, 5, 23, 2), Port: 10006}, []byte("official"))
	send(listen(net.IPv4(127, 0, 0, 2), 0), addr0, []byte("not the subscribed CM4"))
	want := map[string][]byte{"cm4-feed-0": bytes.Repeat([]byte{0x80}, 128), "cm4-feed-10": bytes.Repeat([]byte{0xff}, 128)}
	send(reply0, addr0, want["cm4-feed-0"])
	send(reply10, addr10, want["cm4-feed-10"])
	wait("vision:       1")
	wait("feedback:cm4-feed-0:       1")
	wait("feedback:cm4-feed-10:       1")
	requireOK(t, cmd.Process.Signal(os.Interrupt))
	requireOK(t, cmd.Wait())
	end := time.Now().UnixNano()
	if lease(robot0, true).String() != addr0.String() || lease(robot10, true).String() != addr10.String() {
		t.Fatal("lease released from different socket")
	}
	logs, err := filepath.Glob(filepath.Join(dir, "*.log.gz"))
	requireOK(t, err)
	if len(logs) != 1 {
		t.Fatal(logs)
	}
	r, err := persistence.NewReader(logs[0])
	requireOK(t, err)
	defer r.Close()
	m, err := r.ReadMessage()
	requireOK(t, err)
	if m.MessageType.Id != persistence.MessageSslVision2014 || string(m.Message) != "official" || m.Timestamp < begin || m.Timestamp > end || r.HasMessage() {
		t.Fatal("official stream must contain only the original vision packet", m)
	}
	side := logs[0][:len(logs[0])-len(".log.gz")] + ".feedback"
	data := readFile(t, side)
	if len(data) < 12 {
		t.Fatal("truncated feedback header")
	}
	data = data[12:]
	for len(data) >= 13 && data[0] == 1 {
		n := int(binary.BigEndian.Uint32(data[1:5]))
		if n < 8 || n > len(data)-5 {
			t.Fatal("invalid feedback record length")
		}
		stamp := int64(binary.BigEndian.Uint64(data[5:13]))
		fields, _ := decodeFields(t, data[13:5+n])
		id := string(fields[6])
		payload, ok := want[id]
		if !ok || !bytes.Equal(payload, fields[10]) || stamp < begin || stamp > end {
			t.Fatalf("unexpected feedback record %s at %d: %x", id, stamp, fields[10])
		}
		delete(want, id)
		data = data[5+n:]
	}
	if len(want) != 0 || !bytes.Equal(data, []byte{0x7f, 0, 0, 0, 0}) {
		t.Fatal("missing input, extra input, or bad end marker", want, data)
	}
}
