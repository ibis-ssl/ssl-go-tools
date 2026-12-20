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
	"strconv"
	"strings"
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

func TestConfiguredMulticastFeedsShareOneSidecar(t *testing.T) {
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
		b, e := net.ListenUDP("udp4", &net.UDPAddr{IP: ip, Port: port + 1})
		requireOK(t, a.Close())
		if e == nil {
			basePort = port
			requireOK(t, b.Close())
			break
		}
	}
	if basePort == 0 {
		t.Fatal("could not reserve two consecutive ports")
	}
	inputJSON := fmt.Sprintf(`{"base_address":"239.255.67.34:%d","robot_numbers":[0,1],"version":"1.0"}`, basePort)
	inputs, err := parseFeedbackConfig(strings.NewReader(inputJSON))
	requireOK(t, err)
	enabled, err := validateInputs(inputs)
	requireOK(t, err)
	r, err := reserve(t.TempDir(), time.Now(), enabled)
	requireOK(t, err)
	for _, in := range inputs {
		requireOK(t, in.open(iface))
	}
	tx, err := net.ListenUDP("udp4", &net.UDPAddr{IP: ip})
	requireOK(t, err)
	defer tx.Close()
	pkt := ipv4.NewPacketConn(tx)
	requireOK(t, pkt.SetMulticastInterface(iface))
	requireOK(t, pkt.SetMulticastLoopback(true))
	requireOK(t, pkt.SetMulticastTTL(0))
	ctx, stop := context.WithTimeout(context.Background(), 4*time.Second)
	defer stop()
	done := make(chan error, 1)
	go func() { done <- capture(ctx, r, inputs, iface) }()
	for _, in := range inputs {
		dest, e := net.ResolveUDPAddr("udp4", in.address)
		requireOK(t, e)
		_, e = tx.WriteToUDP([]byte(in.feedback.id), dest)
		requireOK(t, e)
	}
	for inputs[0].received.Load() != 1 || inputs[1].received.Load() != 1 {
		select {
		case <-ctx.Done():
			t.Fatal("timed out waiting for configured multicast datagrams")
		case <-time.After(time.Millisecond):
		}
	}
	stop()
	requireOK(t, <-done)
	b := readFile(t, r.stem+".feedback")[12:]
	seen := map[string]bool{}
	for range 2 {
		if b[0] != 1 {
			t.Fatal("expected data frame")
		}
		n := int(binary.BigEndian.Uint32(b[1:5]))
		fields, _ := decodeFields(t, b[13:5+n])
		id := string(fields[6])
		if id != string(fields[10]) {
			t.Fatal("source ID mismatch", id)
		}
		seen[id] = true
		b = b[5+n:]
	}
	if !seen["cm4-feed-0"] || !seen["cm4-feed-1"] || !bytes.Equal(b, []byte{0x7f, 0, 0, 0, 0}) {
		t.Fatal(seen, b)
	}
}
