package main

import (
	"fmt"
	"strings"
	"testing"
)

func TestFeedbackConfigDerivesAllCM4Endpoints(t *testing.T) {
	in, e := loadFeedbackConfig("feedback.example.json")
	requireOK(t, e)
	if len(in) != 11 {
		t.Fatalf("got %d feeds, want 11", len(in))
	}
	for i, feed := range in {
		if feed.address != fmt.Sprintf("224.5.20.%d:%d", 100+i, 50100+i) || feed.feedback.id != fmt.Sprintf("cm4-feed-%d", i) || feed.feedback.version != nil {
			t.Fatalf("unexpected feed %d: %v", i, feed)
		}
	}
	_, e = validateInputs(append(in, &input{name: "vision", address: "224.5.0.1:50110"}))
	if e == nil || !strings.Contains(e.Error(), "official input") {
		t.Fatalf("expected collision, got %v", e)
	}
}

func TestSimSubscriptions(t *testing.T) {
	inputs, err := loadFeedbackConfig("feedback.sim.json")
	requireOK(t, err)
	if len(inputs) != 11 {
		t.Fatalf("got %d feeds", len(inputs))
	}
	for n, in := range inputs {
		want := fmt.Sprintf("127.0.0.1:%d", 12360+n)
		if in.subscribeTo == nil || in.subscribeTo.String() != want || in.feedback.id != fmt.Sprintf("cm4-feed-%d", n) {
			t.Fatalf("unexpected feed %d: %+v", n, in)
		}
	}
}

func TestInvalidFeedbackConfig(t *testing.T) {
	for _, tc := range []struct{ json, want string }{
		{`{"transport":"subscribe_sim","base_address":"192.168.20.100:12360"}`, "loopback"},
		{`{"transport":"subscribe_sim","base_address":"127.0.0.1:65526"}`, "65535"},
		{`{"base_address":"224.5.20.100:50100","robots":[0]}`, "unknown field"},
		{`{"base_address":"224.5.20.246:50100"}`, "last-octet"},
		{`{"base_address":"224.5.20.100:65526"}`, "65535"},
		{`{"base_address":"224.5.20.100:0"}`, "nonzero"},
		{`{"base_address":"127.0.0.1:50100"}`, "IPv4 multicast"},
		{`{"base_address":"[ff02::1]:50100"}`, "IPv4 multicast"},
		{`{"base_address":"224.5.20.100:invalid"}`, "UDP port"},
		{`{"base_address":"224.5.20.100:50100","robot_numbers":[0]}`, "unknown field"},
		{`{"base_address":"224.5.20.100:50100"} {}`, "exactly one"},
	} {
		if _, e := parseFeedbackConfig(strings.NewReader(tc.json)); e == nil || !strings.Contains(e.Error(), tc.want) {
			t.Errorf("%s: got %v; want %s", tc.json, e, tc.want)
		}
	}
	in, e := parseFeedbackConfig(strings.NewReader(`{"base_address":"224.5.20.245:65525"}`))
	requireOK(t, e)
	if in[10].address != "224.5.20.255:65535" || in[10].feedback.version != nil {
		t.Fatal("max valid endpoint or unknown version")
	}
}
