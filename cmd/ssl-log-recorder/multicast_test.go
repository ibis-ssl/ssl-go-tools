//go:build linux

package main

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"syscall"
	"testing"
	"time"

	"golang.org/x/net/ipv4"
)

// Linux may let a wildcard UDP listener see other multicast memberships on
// the same port. Even then a raw datagram must belong to the configured group.
func TestMulticastGroupIsolation(t *testing.T) {
	iface, err := net.InterfaceByName("lo")
	if errors.Is(err, syscall.EPERM) && os.Getenv("REQUIRE_MULTICAST_TEST") != "1" {
		t.Skipf("sandbox cannot enumerate loopback: %v", err)
	}
	requireOK(t, err)
	ip := net.IPv4(127, 0, 0, 1)
	free, err := net.ListenUDP("udp4", &net.UDPAddr{IP: ip})
	requireOK(t, err)
	port := free.LocalAddr().(*net.UDPAddr).Port
	requireOK(t, free.Close())
	addr := func(group string) string { return net.JoinHostPort(group, strconv.Itoa(port)) }
	a := &input{name: "raw", address: addr("239.255.67.32"), feedback: &feedbackSource{}}
	other := &input{name: "other", address: addr("239.255.67.33"), feedback: &feedbackSource{}}
	requireOK(t, a.open(iface))
	defer a.conn.Close()
	requireOK(t, other.open(iface))
	defer other.conn.Close()
	requireOK(t, a.conn.SetReadDeadline(time.Now().Add(2*time.Second)))
	tx, err := net.ListenUDP("udp4", &net.UDPAddr{IP: ip})
	requireOK(t, err)
	defer tx.Close()
	pkt := ipv4.NewPacketConn(tx)
	requireOK(t, pkt.SetMulticastInterface(iface))
	requireOK(t, pkt.SetMulticastLoopback(true))
	requireOK(t, pkt.SetMulticastTTL(0))
	for _, in := range []*input{other, a} {
		dst, e := net.ResolveUDPAddr("udp4", in.address)
		requireOK(t, e)
		_, e = tx.WriteToUDP([]byte(in.name), dst)
		requireOK(t, e)
	}
	var got [][]byte
	requireOK(t, a.receive(func(_ int64, b []byte) error {
		got = append(got, bytes.Clone(b))
		if bytes.Equal(b, []byte("raw")) {
			return a.conn.Close()
		}
		return nil
	}))
	if len(got) != 1 || string(got[0]) != "raw" {
		t.Fatal("received from another feed", got)
	}
}

func TestConfiguredMulticastRecordsLateMachineFromFirstDatagram(t *testing.T) {
	iface, err := net.InterfaceByName("lo")
	if errors.Is(err, syscall.EPERM) && os.Getenv("REQUIRE_MULTICAST_TEST") != "1" {
		t.Skipf("sandbox cannot enumerate loopback: %v", err)
	}
	requireOK(t, err)
	ip := net.IPv4(127, 0, 0, 1)
	var basePort int
	for range 20 {
		a, e := net.ListenUDP("udp4", &net.UDPAddr{IP: ip})
		requireOK(t, e)
		port := a.LocalAddr().(*net.UDPAddr).Port
		reservations := []*net.UDPConn{a}
		for i := 1; i <= 10 && port+i <= 65535; i++ {
			c, e := net.ListenUDP("udp4", &net.UDPAddr{IP: ip, Port: port + i})
			if e != nil {
				break
			}
			reservations = append(reservations, c)
		}
		for _, c := range reservations {
			requireOK(t, c.Close())
		}
		if len(reservations) == 11 {
			basePort = port
			break
		}
	}
	if basePort == 0 {
		t.Fatal("could not reserve consecutive ports")
	}
	tx, e := net.ListenUDP("udp4", &net.UDPAddr{IP: ip})
	requireOK(t, e)
	defer tx.Close()
	pkt := ipv4.NewPacketConn(tx)
	requireOK(t, pkt.SetMulticastInterface(iface))
	requireOK(t, pkt.SetMulticastLoopback(true))
	requireOK(t, pkt.SetMulticastTTL(0))

	dir := t.TempDir()
	config := filepath.Join(dir, "feedback.json")
	requireOK(t, os.WriteFile(config, fmt.Appendf(nil, `{"base_address":"239.255.67.34:%d"}`, basePort), 0600))
	ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestRecorderChild$", "--", "-vision-legacy-enabled=false", "-vision-enabled=false", "-vision-tracker-enabled=false", "-referee-enabled=false", "-feedback-config", config, "-interface", "lo", "-output-dir", dir)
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
	send := func(n int, data string) {
		dst := net.UDPAddr{IP: net.IPv4(239, 255, 67, byte(34+n)), Port: basePort + n}
		_, e := tx.WriteToUDP([]byte(data), &dst)
		requireOK(t, e)
	}
	// All receive sockets exist before this line. No traffic has arrived from
	// any machine. Confirm 0 is being written before machine 10 is first seen.
	wait("Recording ")
	send(0, "machine 0 first")
	wait("feedback:cm4-feed-0:       1")
	send(10, "machine 10 first")
	wait("feedback:cm4-feed-10:       1")
	requireOK(t, cmd.Process.Signal(os.Interrupt))
	requireOK(t, cmd.Wait())
	sides, e := filepath.Glob(filepath.Join(dir, "*.feedback"))
	requireOK(t, e)
	if len(sides) != 1 {
		t.Fatal(sides)
	}
	b := readFile(t, sides[0])[12:]
	for _, g := range []struct{ id, payload string }{{"cm4-feed-0", "machine 0 first"}, {"cm4-feed-10", "machine 10 first"}} {
		if len(b) < 13 || b[0] != 1 {
			t.Fatal("expected data frame", g)
		}
		n := int(binary.BigEndian.Uint32(b[1:5]))
		fields, nums := decodeFields(t, b[13:5+n])
		if string(fields[6]) != g.id || string(fields[10]) != g.payload || len(nums) != 1 {
			t.Fatal("wrong source or payload or inferred tag", g, fields, nums)
		}
		b = b[5+n:]
	}
	if !bytes.Equal(b, []byte{0x7f, 0, 0, 0, 0}) {
		t.Fatal("unexpected data for silent machines or missing end", b)
	}
}
