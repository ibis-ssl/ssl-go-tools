package main

import (
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/netip"
	"os"
	"strconv"
)

// The CM4 distribution contract defines machine numbers 0 through 10.
const lastCM4Feed = 10

type feedbackConfig struct {
	BaseAddress string `json:"base_address"`
	Format      string `json:"format"`
	Version     string `json:"version"`
}

func loadFeedbackConfig(path string) ([]*input, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	in, err := parseFeedbackConfig(f)
	if err != nil {
		return nil, fmt.Errorf("feedback config %s: %w", path, err)
	}
	return in, nil
}

func parseFeedbackConfig(r io.Reader) ([]*input, error) {
	d := json.NewDecoder(r)
	d.DisallowUnknownFields()
	var c feedbackConfig
	if err := d.Decode(&c); err != nil {
		return nil, err
	}
	if _, err := d.Token(); err != io.EOF {
		return nil, fmt.Errorf("expected exactly one feedback config JSON object")
	}
	host, _, err := net.SplitHostPort(c.BaseAddress)
	if err != nil {
		return nil, fmt.Errorf("base_address: %w", err)
	}
	base, err := netip.ParseAddr(host)
	if err != nil || !base.Is4() || !base.IsMulticast() {
		return nil, fmt.Errorf("base_address must use a literal IPv4 multicast address")
	}
	port, err := listenPort(c.BaseAddress)
	if err != nil {
		return nil, fmt.Errorf("base_address: %w", err)
	}
	if port == 0 {
		return nil, fmt.Errorf("base_address UDP port must be nonzero")
	}
	if c.Format == "" {
		c.Format = "cm4.raw"
	}
	ip := base.As4()
	if int(ip[3])+lastCM4Feed > 255 {
		return nil, fmt.Errorf("base_address IPv4 last-octet must leave room for CM4 feeds 0..%d", lastCM4Feed)
	}
	if port+lastCM4Feed > 65535 {
		return nil, fmt.Errorf("base_address UDP range exceeds 65535 for CM4 feeds 0..%d", lastCM4Feed)
	}
	raw := make([]string, 0, lastCM4Feed+1)
	for n := 0; n <= lastCM4Feed; n++ {
		ip := base.As4()
		ip[3] += byte(n)
		addr := net.JoinHostPort(netip.AddrFrom4(ip).String(), strconv.Itoa(port+n))
		raw = append(raw, fmt.Sprintf("cm4-feed-%d=%s", n, addr))
	}
	return feedbackInputs("", "", raw, c.Format, c.Version)
}
