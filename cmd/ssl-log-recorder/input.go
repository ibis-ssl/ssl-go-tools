package main

import (
	"errors"
	"fmt"
	"net"
	"sync/atomic"
	"time"

	"github.com/RoboCup-SSL/ssl-go-tools/pkg/persistence"
	"github.com/libp2p/go-reuseport"
	"golang.org/x/net/ipv4"
)

type input struct {
	name, address string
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
	addr, err := net.ResolveUDPAddr("udp4", in.address)
	if err != nil {
		return err
	}
	if !addr.IP.IsMulticast() {
		in.conn, err = net.ListenUDP("udp4", addr)
		return err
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
			return err
		}
		in.received.Add(1)
	}
}
