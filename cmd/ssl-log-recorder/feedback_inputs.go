package main

import (
	"fmt"
	"net"
	"strconv"
	"strings"
)

// Accept the original single-source flags and the repeatable source=address
// form together. All inputs are raw; identity never comes from the payload.
func feedbackInputs(addr, id string, extra []string, format, version string) ([]*input, error) {
	var result []*input
	add := func(label, id, address string) error {
		src, err := newSource(id, format, version)
		if err != nil {
			return fmt.Errorf("%s: %w", label, err)
		}
		result = append(result, &input{name: label, address: address, feedback: &src})
		return nil
	}
	if addr != "" {
		if err := add("feedback", id, addr); err != nil {
			return nil, err
		}
	}
	for _, cfg := range extra {
		id, addr, ok := strings.Cut(cfg, "=")
		if !ok || addr == "" {
			return nil, fmt.Errorf("feedback-input must be source-id=address:port: %q", cfg)
		}
		if err := add("feedback:"+id, id, addr); err != nil {
			return nil, err
		}
	}
	return result, nil
}

func validateInputs(inputs []*input) (bool, error) {
	ids := map[string]bool{}
	ports := map[int]string{}
	for _, in := range inputs {
		if in.feedback == nil {
			continue
		}
		id := in.feedback.id
		if ids[id] {
			return false, fmt.Errorf("duplicate feedback source ID %q", id)
		}
		ids[id] = true
		if in.subscribeTo != nil {
			continue // peer ports are not local listening ports
		}
		port, err := listenPort(in.address)
		if err != nil {
			return false, fmt.Errorf("%s: %w", in.name, err)
		}
		if port == 0 {
			return false, fmt.Errorf("%s: feedback requires a nonzero UDP port", in.name)
		}
		// Go can bind multicast to a wildcard socket. Keep ports exclusive to
		// avoid alias/group overlap, including systems without destination metadata.
		if earlier, ok := ports[port]; ok {
			return false, fmt.Errorf("feedback UDP port %d is shared by %q and %q", port, earlier, id)
		}
		ports[port] = id
	}
	for _, in := range inputs {
		if in.feedback != nil {
			continue
		}
		port, err := listenPort(in.address)
		if err != nil {
			return false, fmt.Errorf("%s: %w", in.name, err)
		}
		if id, ok := ports[port]; ok {
			return false, fmt.Errorf("official input %q and feedback source %q share UDP port %d", in.name, id, port)
		}
	}
	return len(ids) > 0, nil
}

// Check address syntax without doing DNS or touching the live network. A
// temporarily unavailable interface, route, or hostname is not a bad config.
func listenPort(address string) (int, error) {
	host, port, err := net.SplitHostPort(address)
	if err != nil {
		return 0, err
	}
	n, err := strconv.ParseUint(port, 10, 16)
	if err != nil {
		return 0, fmt.Errorf("invalid UDP port %q: %w", port, err)
	}
	if strings.Contains(host, ":") || strings.IndexFunc(host, func(r rune) bool { return r <= ' ' }) >= 0 {
		return 0, fmt.Errorf("invalid UDP4 host %q", host)
	}
	return int(n), nil
}
