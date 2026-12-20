package main

import (
	"bytes"
	"context"
	"encoding/binary"
	"fmt"
	"net"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestFeedbackInputValidation(t *testing.T) {
	for _, tc := range []struct {
		name, legacy, legacyID string
		extra                  []string
		official, want         string
	}{
		{name: "disabled"},
		{name: "legacy", legacy: "127.0.0.1:50110", legacyID: "cm4"},
		{name: "multiple", legacy: "127.0.0.1:50110", legacyID: "cm4", extra: []string{"other=127.0.0.1:50111"}},
		{name: "missing assignment", extra: []string{"127.0.0.1:50110"}, want: "source-id=address:port"},
		{name: "no source", extra: []string{"=127.0.0.1:50110"}, want: "nonempty"},
		{name: "duplicate ID", legacy: "127.0.0.1:50110", legacyID: "cm4", extra: []string{"cm4=127.0.0.1:50111"}, want: "duplicate feedback source ID"},
		{name: "duplicate socket", extra: []string{"a=127.0.0.1:50110", "b=127.0.0.1:50110"}, want: "50110 is shared"},
		{name: "overlapping groups", extra: []string{"a=224.5.20.110:50110", "b=224.5.20.111:50110"}, want: "50110 is shared"},
		{name: "duplicate official", extra: []string{"raw=127.0.0.1:50110"}, official: "224.5.20.110:50110", want: "official input"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			inputs, err := feedbackInputs(tc.legacy, tc.legacyID, tc.extra, "cm4.raw", "1.0")
			var enabled bool
			if err == nil {
				if tc.official != "" {
					inputs = append(inputs, &input{name: "vision", address: tc.official})
				}
				enabled, err = validateInputs(inputs)
			}
			if tc.want != "" {
				if err == nil || !strings.Contains(err.Error(), tc.want) {
					t.Fatalf("got %v; want %q", err, tc.want)
				}
				return
			}
			requireOK(t, err)
			if enabled != (tc.legacy != "" || len(tc.extra) > 0) {
				t.Fatalf("unexpected sidecar enabled=%v", enabled)
			}
		})
	}
}

func TestConcurrentFeedbackDatagrams(t *testing.T) {
	const packets = 80
	dir := t.TempDir()
	r, err := reserve(dir, time.Now(), true)
	requireOK(t, err)
	inputs, err := parseFeedbackConfig(strings.NewReader(`{"base_address":"239.255.67.31:50100","version":"1.0"}`))
	requireOK(t, err)
	inputs = []*input{inputs[0], inputs[10]}
	listeners := map[string]string{}
	for _, in := range inputs {
		in.address = "127.0.0.1:0" // exercise the same configured sources through available UDP loopback
		requireOK(t, in.open(nil))
		listeners[in.name] = in.conn.LocalAddr().String()

	}
	ctx, stop := context.WithCancel(context.Background())
	defer stop()
	done := make(chan error, 1)
	go func() { done <- capture(ctx, r, inputs, nil) }()
	earliest := time.Now().UnixNano()
	var wg sync.WaitGroup
	results := make(chan error, len(inputs))
	for _, in := range inputs {
		wg.Add(1)
		go func(in *input) {
			defer wg.Done()
			conn, e := net.Dial("udp4", listeners[in.name])
			if e != nil {
				results <- e
				return
			}
			defer conn.Close()
			for n := 0; n < packets; n++ {
				data := []byte(fmt.Sprintf("%s:%d", in.feedback.id, n))
				if _, e = conn.Write(data); e != nil {
					results <- e
					return
				}
				until := time.Now().Add(4 * time.Second)
				for in.received.Load() <= uint64(n) {
					if time.Now().After(until) {
						results <- fmt.Errorf("%s accepted only %d packets", in.name, in.received.Load())
						return
					}
					time.Sleep(time.Millisecond)
				}
			}
		}(in)
	}
	wg.Wait()
	close(results)
	latest := time.Now().UnixNano()
	stop()
	requireOK(t, <-done)
	for e := range results {
		requireOK(t, e)
	}
	b := readFile(t, r.stem+".feedback")[12:]
	sequence := map[string]int{"cm4-feed-0": 0, "cm4-feed-10": 0}
	for i := 0; i < packets*2; i++ {
		if len(b) < 13 || b[0] != 1 {
			t.Fatalf("invalid frame %d", i)
		}
		n := int(binary.BigEndian.Uint32(b[1:5]))
		if n < 8 || n > len(b)-5 {
			t.Fatalf("invalid frame length %d", n)
		}
		stamp := int64(binary.BigEndian.Uint64(b[5:13]))
		if stamp < earliest || stamp > latest {
			t.Fatal("invalid receive time", stamp)
		}
		strs, nums := decodeFields(t, b[13:5+n])
		id := string(strs[6])
		seq, ok := sequence[id]
		if !ok || string(strs[10]) != fmt.Sprintf("%s:%d", id, seq) || len(strs) != 4 || len(nums) != 3 {
			t.Fatalf("bad source or frame %d: %q %q", i, id, strs[10])
		}
		sequence[id]++
		b = b[5+n:]
	}
	if sequence["cm4-feed-0"] != packets || sequence["cm4-feed-10"] != packets || !bytes.Equal(b, []byte{0x7f, 0, 0, 0, 0}) {
		t.Fatal(sequence, b)
	}
}
