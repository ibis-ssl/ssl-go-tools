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

type feedbackConfig struct {
	BaseAddress  string `json:"base_address"`
	RobotNumbers []*int `json:"robot_numbers"`
	Format       string `json:"format"`
	Version      string `json:"version"`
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
	if len(c.RobotNumbers) == 0 {
		return nil, fmt.Errorf("robot_numbers must not be empty")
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
	raw := make([]string, 0, len(c.RobotNumbers))
	seen := map[int]bool{}
	for _, number := range c.RobotNumbers {
		if number == nil {
			return nil, fmt.Errorf("robot_numbers requires integer entries, not null")
		}
		n := *number
		if seen[n] {
			return nil, fmt.Errorf("duplicate robot number %d", n)
		}
		seen[n] = true
		ip := base.As4()
		if n < 0 || n > 255-int(ip[3]) {
			return nil, fmt.Errorf("robot number %d exceeds base IPv4 last-octet range", n)
		}
		if port+n > 65535 {
			return nil, fmt.Errorf("UDP port exceeds 65535 for robot number %d", n)
		}
		ip[3] += byte(n)
		addr := net.JoinHostPort(netip.AddrFrom4(ip).String(), strconv.Itoa(port+n))
		raw = append(raw, fmt.Sprintf("cm4-feed-%d=%s", n, addr))
	}
	return feedbackInputs("", "", raw, c.Format, c.Version)
}
