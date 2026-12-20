package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net"
	"strconv"
	"sync/atomic"
	"time"

	"github.com/RoboCup-SSL/ssl-go-tools/pkg/persistence"
	"github.com/libp2p/go-reuseport"
	"golang.org/x/net/ipv4"
)

type input struct {
	name, address string
	subscribeTo   *net.UDPAddr // CM4 control endpoint; replies target our ephemeral socket
	implicit      bool         // built-in feedback sources must not prevent official recording
	kind          persistence.MessageId
	feedback      *feedbackSource
	conn          net.PacketConn
	received      atomic.Uint64
	group         *ipv4.PacketConn
	dest          net.IP
}

// Use one socket per input. Official groups can receive on all eligible NICs.
// Feedback joins exactly once (the route-selected or explicitly selected NIC).
func (in *input) open(iface *net.Interface) error {
	return in.openContext(context.Background(), iface)
}

func (in *input) openContext(ctx context.Context, iface *net.Interface) error {
	if in.subscribeTo != nil {
		conn, err := openSubscriptionSocket(iface)
		if err == nil {
			in.conn = conn
		}
		return err
	}
	host, portText, err := net.SplitHostPort(in.address)
	if err != nil {
		return err
	}
	port, err := strconv.ParseUint(portText, 10, 16)
	if err != nil {
		return err
	}
	addr := &net.UDPAddr{IP: net.ParseIP(host), Port: int(port)}
	if host != "" && addr.IP == nil {
		ips, err := net.DefaultResolver.LookupIP(ctx, "ip4", host)
		if err != nil {
			return err
		}
		addr.IP = ips[0]
	}
	if !addr.IP.IsMulticast() {
		c, err := net.ListenUDP("udp4", addr)
		if err != nil {
			return err
		}
		in.conn = c
		return nil
	}
	c, err := reuseport.ListenPacket("udp4", addr.String())
	if err != nil {
		return err
	}
	p := ipv4.NewPacketConn(c)
	if iface != nil || in.feedback != nil {
		err = p.JoinGroup(iface, addr)
	} else {
		var all []net.Interface
		all, err = net.Interfaces()
		if err == nil {
			joined := false
			for i := range all {
				if all[i].Flags&(net.FlagUp|net.FlagMulticast) != net.FlagUp|net.FlagMulticast {
					continue
				}
				if p.JoinGroup(&all[i], addr) == nil {
					joined = true
				}
			}
			if !joined {
				err = fmt.Errorf("cannot join multicast group %s on any interface", addr)
			}
		}
	}
	if err != nil {
		_ = c.Close()
		return err
	}
	// Go binds multicast listeners to wildcard addresses. Where packet metadata
	// is supported, discard datagrams sent to other groups or unicast.
	if err := p.SetControlMessage(ipv4.FlagDst, true); err == nil {
		in.group = p
		in.dest = addr.IP
	}
	in.conn = c
	return nil
}

func (in *input) receive(consume func(int64, []byte) error) error {
	data := make([]byte, 65535)
	for {
		var n int
		var err error
		var cm *ipv4.ControlMessage
		if in.group != nil {
			n, cm, _, err = in.group.ReadFrom(data)
		} else {
			n, _, err = in.conn.ReadFrom(data)
		}
		if err != nil {
			if errors.Is(err, net.ErrClosed) {
				return nil
			}
			return err
		}
		stamp := time.Now().UnixNano()
		if in.group != nil && (cm == nil || !in.dest.Equal(cm.Dst)) {
			continue
		}
		if err := consume(stamp, data[:n]); err != nil {
			return inputWriteError{err}
		}
		in.received.Add(1)
	}
}

type inputWriteError struct{ error }

func (in *input) run(ctx context.Context, iface *net.Interface, consume func(int64, []byte) error) error {
	waiting := false
	for ctx.Err() == nil {
		err := in.runSocket(ctx, iface, consume)
		var writeErr inputWriteError
		if errors.As(err, &writeErr) {
			return writeErr.error
		}
		if ctx.Err() != nil {
			return nil
		}
		if in.feedback != nil && in.subscribeTo == nil {
			return err
		}
		if !waiting {
			kind := "Official"
			if in.feedback != nil {
				kind = "Feedback"
			}
			log.Printf("%s input %s unavailable, retrying: %v", kind, in.name, err)
			waiting = true
		}
		timer := time.NewTimer(time.Second)
		select {
		case <-ctx.Done():
			timer.Stop()
			return nil
		case <-timer.C:
		}
	}
	return nil
}

func (in *input) runSocket(ctx context.Context, iface *net.Interface, consume func(int64, []byte) error) error {
	if in.conn == nil {
		if err := in.openContext(ctx, iface); err != nil {
			return err
		}
	}
	c := in.conn
	if in.subscribeTo != nil {
		defer func() { _ = c.Close(); in.conn = nil }()
		return in.receiveSubscription(ctx, consume)
	}
	stop := context.AfterFunc(ctx, func() { _ = c.Close() })
	defer func() {
		stop()
		_ = c.Close()
		in.conn = nil
		in.group = nil
	}()
	log.Printf("Listening on %s (%s)", in.name, c.LocalAddr())
	return in.receive(consume)
}
