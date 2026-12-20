package main

import (
	"strings"
	"testing"
)

func TestFeedbackConfigDerivesCIDRAndPort(t *testing.T) {
	in, e := parseFeedbackConfig(strings.NewReader(`{"base_address":"224.5.20.100:50100","robot_numbers":[0,1,10],"version":"1.0"}`))
	requireOK(t, e)
	addresses := []string{"224.5.20.100:50100", "224.5.20.101:50101", "224.5.20.110:50110"}
	ids := []string{"cm4-feed-0", "cm4-feed-1", "cm4-feed-10"}
	if len(in) != len(addresses) {
		t.Fatal(in)
	}
	for i := range addresses {
		if in[i].address != addresses[i] || in[i].feedback.id != ids[i] {
			t.Fatal(in[i])
		}
	}
	_, e = validateInputs(append(in, &input{name: "vision", address: "224.5.0.1:50110"}))
	if e == nil || !strings.Contains(e.Error(), "official input") {
		t.Fatalf("expected collision, got %v", e)
	}
}

func TestInvalidFeedbackConfig(t *testing.T) {
	for _, tc := range []struct{ json, want string }{
		{`{"base_address":"224.5.20.250:50100","robot_numbers":[6]}`, "last-octet"},
		{`{"base_address":"224.5.20.100:65535","robot_numbers":[1]}`, "65535"},
		{`{"base_address":"224.5.20.100:0","robot_numbers":[0]}`, "nonzero"},
		{`{"base_address":"224.5.20.100:50100","robot_numbers":[-1]}`, "last-octet"},
		{`{"base_address":"224.5.20.100:50100","robot_numbers":[1,1]}`, "duplicate"},
		{`{"base_address":"224.5.20.100:50100","robot_numbers":[null]}`, "not null"},
		{`{"base_address":"224.5.20.100:50100","robot_numbers":[]}`, "empty"},
		{`{"base_address":"127.0.0.1:50100","robot_numbers":[0]}`, "IPv4 multicast"},
		{`{"base_address":"[ff02::1]:50100","robot_numbers":[0]}`, "IPv4 multicast"},
		{`{"base_address":"224.5.20.100:invalid","robot_numbers":[0]}`, "UDP port"},
		{`{"base_address":"224.5.20.100:50100","robots":[0]}`, "unknown field"},
		{`{"base_address":"224.5.20.100:50100","robot_numbers":[0]} {}`, "exactly one"},
	} {
		if _, e := parseFeedbackConfig(strings.NewReader(tc.json)); e == nil || !strings.Contains(e.Error(), tc.want) {
			t.Errorf("%s: got %v; want %s", tc.json, e, tc.want)
		}
	}
	in, e := parseFeedbackConfig(strings.NewReader(`{"base_address":"224.5.20.254:65534","robot_numbers":[1]}`))
	requireOK(t, e)
	if in[0].address != "224.5.20.255:65535" || in[0].feedback.version != nil {
		t.Fatal("max valid endpoint or unknown version")
	}
}
