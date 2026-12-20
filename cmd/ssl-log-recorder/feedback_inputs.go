package main

import (
	"fmt"
	"net"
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
		a, err := net.ResolveUDPAddr("udp4", in.address)
		if err != nil {
			return false, fmt.Errorf("%s: %w", in.name, err)
		}
		if a.Port == 0 {
			return false, fmt.Errorf("%s: feedback requires a nonzero UDP port", in.name)
		}
		// Go can bind multicast to a wildcard socket. Keep ports exclusive to
		// avoid alias/group overlap, including systems without destination metadata.
		if earlier, ok := ports[a.Port]; ok {
			return false, fmt.Errorf("feedback UDP port %d is shared by %q and %q", a.Port, earlier, id)
		}
		ports[a.Port] = id
	}
	if len(ports) == 0 {
		return false, nil
	}
	for _, in := range inputs {
		if in.feedback != nil {
			continue
		}
		a, err := net.ResolveUDPAddr("udp4", in.address)
		if err != nil {
			return false, fmt.Errorf("%s: %w", in.name, err)
		}
		if id, ok := ports[a.Port]; ok {
			return false, fmt.Errorf("official input %q and feedback source %q share UDP port %d", in.name, id, a.Port)
		}
	}
	return true, nil
}
