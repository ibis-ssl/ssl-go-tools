package main

import (
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"time"
)

// CM4 lease frames: sync, CRC-8/ATM over the last three bytes, version,
// lease in seconds, reserved. The only two leases we send are 5 s and 0 s.
var subscribeCM4 = [...]byte{0xab, 0x5b, 0x2a, 1, 5, 0}
var unsubscribeCM4 = [...]byte{0xab, 0x5b, 0x6b, 1, 0, 0}

func openSubscriptionSocket(iface *net.Interface) (*net.UDPConn, error) {
	local := &net.UDPAddr{} // one independent ephemeral reply port per feed
	if iface != nil {
		addrs, err := iface.Addrs()
		if err != nil {
			return nil, err
		}
		for _, a := range addrs {
			if ip, ok := a.(*net.IPNet); ok && ip.IP.To4() != nil {
				local.IP = ip.IP.To4()
				break
			}
		}
		if local.IP == nil {
			return nil, fmt.Errorf("no IPv4 address on interface %s", iface.Name)
		}
	}
	return net.ListenUDP("udp4", local)
}

// The destination of feedback is specified by the lease; its source port is
// not part of the protocol. Accept the configured peer IP on this socket.
func (in *input) receiveSubscription(ctx context.Context, consume func(int64, []byte) error) error {
	c := in.conn
	var renew time.Time
	buf := make([]byte, 65535)
	defer func() {
		if !renew.IsZero() {
			_, _ = c.WriteTo(unsubscribeCM4[:], in.subscribeTo)
		}
	}()
	for ctx.Err() == nil {
		if now := time.Now(); !now.Before(renew) {
			if _, err := c.WriteTo(subscribeCM4[:], in.subscribeTo); err != nil {
				return err
			}
			renew = now.Add(time.Second)
			if err := c.SetReadDeadline(renew); err != nil {
				return err
			}
		}
		n, from, err := c.ReadFrom(buf)
		if errors.Is(err, os.ErrDeadlineExceeded) {
			continue
		}
		if err != nil {
			return err
		}
		stamp := time.Now().UnixNano()
		if !from.(*net.UDPAddr).IP.Equal(in.subscribeTo.IP) {
			continue
		}
		if err := consume(stamp, buf[:n]); err != nil {
			return inputWriteError{err}
		}
		in.received.Add(1)
	}
	return nil
}
