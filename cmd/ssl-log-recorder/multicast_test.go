//go:build linux

package main

import (
	"bytes"
	"errors"
	"net"
	"os"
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
