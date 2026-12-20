package main

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/netip"
	"os"
	"strconv"
	"strings"
)

// The CM4 distribution contract defines machine numbers 0 through 10.
const lastCM4Feed = 10

//go:embed feedback.default.json
var defaultFeedbackConfig string

type feedbackConfig struct {
	Transport   string `json:"transport"`
	BaseAddress string `json:"base_address"`
	Format      string `json:"format"`
	Version     string `json:"version"`
}

// Empty -feedback-config is used by existing launchers and means no override.
func selectFeedbackInputs(enabled, explicitEnabled bool, env, path string, manual bool) ([]*input, error) {
	if !explicitEnabled && env != "" {
		v, err := strconv.ParseBool(env)
		if err != nil {
			return nil, fmt.Errorf("SSL_LOG_RECORDER_FEEDBACK_ENABLED: %w", err)
		}
		enabled = v
	}
	switch {
	case !enabled:
		// Launchers can keep a mounted config even in an official-only run.
		return nil, nil
	case path != "" && manual:
		return nil, fmt.Errorf("-feedback-config cannot be combined with manual feedback flags")
	case path != "":
		return loadFeedbackConfig(path)
	case manual:
		if *feedbackAddr == "" && len(extraFeedback) == 0 {
			return nil, fmt.Errorf("manual feedback settings require -feedback-address or -feedback-input")
		}
		return feedbackInputs(*feedbackAddr, *feedbackID, extraFeedback, *feedbackFormat, *feedbackVersion)
	default:
		inputs, err := parseFeedbackConfig(strings.NewReader(defaultFeedbackConfig))
		for _, in := range inputs {
			in.implicit = true
		}
		return inputs, err
	}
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
	sim := c.Transport == "subscribe_sim"
	subscribe := c.Transport == "subscribe" || sim
	if sim && !base.IsLoopback() {
		return nil, fmt.Errorf("subscribe_sim requires an IPv4 loopback address")
	}
	if c.Transport != "" && !subscribe {
		return nil, fmt.Errorf("unknown feedback transport %q", c.Transport)
	}
	if subscribe {
		if err != nil || !base.Is4() || !(base.IsGlobalUnicast() || base.IsLoopback()) {
			return nil, fmt.Errorf("subscription base_address must use a literal IPv4 unicast address")
		}
	} else if err != nil || !base.Is4() || !base.IsMulticast() {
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
	if !sim && int(ip[3])+lastCM4Feed > 255 {
		return nil, fmt.Errorf("base_address IPv4 last-octet must leave room for CM4 feeds 0..%d", lastCM4Feed)
	}
	if (!subscribe || sim) && port+lastCM4Feed > 65535 {
		return nil, fmt.Errorf("base_address UDP range exceeds 65535 for CM4 feeds 0..%d", lastCM4Feed)
	}
	var inputs []*input
	for n := 0; n <= lastCM4Feed; n++ {
		ip := base.As4()
		// cm4-sim shares one host and assigns a subscription port per robot.
		if !sim {
			ip[3] += byte(n)
		}
		peerPort := port
		if !subscribe || sim {
			peerPort += n
		}
		id := fmt.Sprintf("cm4-feed-%d", n)
		src, err := newSource(id, c.Format, c.Version)
		if err != nil {
			return nil, err
		}
		peer := netip.AddrPortFrom(netip.AddrFrom4(ip), uint16(peerPort))
		in := &input{name: "feedback:" + id, feedback: &src}
		if subscribe {
			in.subscribeTo = net.UDPAddrFromAddrPort(peer)
		}
		in.address = peer.String()
		inputs = append(inputs, in)
	}
	return inputs, nil
}
