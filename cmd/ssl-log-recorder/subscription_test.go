package main

import (
	"strings"
	"testing"
)

func TestFeedbackSelection(t *testing.T) {
	for _, tc := range []struct {
		name, env, path       string
		enabled, flag, manual bool
		want                  string
		count                 int
	}{
		{name: "no flags", enabled: true, count: 11},
		{name: "empty config", enabled: true, path: "", count: 11},
		{name: "off by flag", flag: true},
		{name: "off by environment", enabled: true, env: "false"},
		{name: "flag wins", enabled: true, flag: true, env: "false", count: 11},
		{name: "bad environment", enabled: true, env: "typo", want: "SSL_LOG_RECORDER_FEEDBACK_ENABLED"},
		{name: "invalid path does not fall back", enabled: true, path: "does-not-exist.json", want: "does-not-exist.json"},
		{name: "off flag ignores configured inputs", path: "feedback.example.json", flag: true},
		{name: "off environment does not open the configured file", enabled: true, env: "false", path: "missing.json"},
		{name: "manual plus config", enabled: true, path: "feedback.example.json", manual: true, want: "combined"},
		{name: "old config replaces defaults", enabled: true, path: "feedback.example.json", count: 11},
	} {
		t.Run(tc.name, func(t *testing.T) {
			in, err := selectFeedbackInputs(tc.enabled, tc.flag, tc.env, tc.path, tc.manual)
			if tc.want != "" {
				if err == nil || !strings.Contains(err.Error(), tc.want) {
					t.Fatalf("got %v; want %s", err, tc.want)
				}
				return
			}
			requireOK(t, err)
			if len(in) != tc.count {
				t.Fatalf("got %d sources, want %d", len(in), tc.count)
			}
			if tc.count == 0 {
				return
			}
			if tc.path != "" {
				if in[0].subscribeTo != nil || in[0].implicit || in[10].address != "224.5.20.110:50110" {
					t.Fatal("explicit passive inputs changed")
				}
				return
			}
			if in[0].subscribeTo == nil || !in[0].implicit || in[0].address != "192.168.20.100:12360" || in[10].address != "192.168.20.110:12360" {
				t.Fatal("unexpected built-in CM4 endpoints")
			}
			side, err := validateInputs(append(in, &input{name: "test", address: "127.0.0.1:12360"}))
			requireOK(t, err)
			if !side {
				t.Fatal("subscription-only input must create a sidecar")
			}
		})
	}
}

func TestSubscriptionRejectsInvalidExplicitConfig(t *testing.T) {
	for _, input := range []string{
		`{"transport":"typo","base_address":"192.168.20.100:12360"}`,
		`{"transport":"subscribe","base_address":"224.5.20.100:50100"}`,
		`{"transport":"subscribe","base_address":"0.0.0.0:12360"}`,
		`{"transport":"subscribe","base_address":"192.168.20.250:12360"}`,
	} {
		if _, err := parseFeedbackConfig(strings.NewReader(input)); err == nil {
			t.Fatalf("accepted %s", input)
		}
	}
}
