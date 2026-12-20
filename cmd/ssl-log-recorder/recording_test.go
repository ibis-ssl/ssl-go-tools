package main

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/RoboCup-SSL/ssl-go-tools/pkg/persistence"
	"google.golang.org/protobuf/encoding/protowire"
)

func requireOK(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}
func readFile(t *testing.T, p string) []byte {
	t.Helper()
	v, e := os.ReadFile(p)
	requireOK(t, e)
	return v
}
func inflated(t *testing.T, p string) []byte {
	t.Helper()
	g, e := gzip.NewReader(bytes.NewReader(readFile(t, p)))
	requireOK(t, e)
	v, e := io.ReadAll(g)
	requireOK(t, e)
	requireOK(t, g.Close())
	return v
}

func TestOfficialMatchesOriginalWriter(t *testing.T) {
	for _, on := range []bool{false, true} {
		t.Run(fmt.Sprint(on), func(t *testing.T) {
			dir := t.TempDir()
			r, err := reserve(dir, time.Now(), on)
			requireOK(t, err)
			ref, err := persistence.NewWriter(filepath.Join(dir, "reference.log.gz"))
			requireOK(t, err)
			msgs := []persistence.Message{{Timestamp: 77, MessageType: persistence.MessageType{Id: persistence.MessageSslVision2014}, Message: []byte{1, 2}}, {Timestamp: 70, MessageType: persistence.MessageType{Id: persistence.MessageSslRefbox2013}, Message: []byte{3}}}
			for _, m := range msgs {
				requireOK(t, ref.Write(&m))
				requireOK(t, r.official.Write(&m))
			}
			requireOK(t, ref.Close())
			requireOK(t, r.finish(nil, nil))
			if !bytes.Equal(inflated(t, r.stem+".log.gz"), inflated(t, filepath.Join(dir, "reference.log.gz"))) {
				t.Fatal("changed official wire bytes")
			}
			reader, e := persistence.NewReader(r.stem + ".log.gz")
			requireOK(t, e)
			defer reader.Close()
			for _, want := range msgs {
				v, e := reader.ReadMessage()
				requireOK(t, e)
				if v.Timestamp != want.Timestamp || v.MessageType.Id != want.MessageType.Id || !bytes.Equal(v.Message, want.Message) {
					t.Fatal(v)
				}
			}
			if reader.HasMessage() {
				t.Fatal("unexpected official message")
			}
			if on {
				b := readFile(t, r.stem+".feedback")
				if !bytes.Equal(b, []byte("IBISFBLG\x00\x00\x00\x01\x7f\x00\x00\x00\x00")) {
					t.Fatal(b)
				}
			} else {
				if _, e := os.Stat(r.stem + ".feedback"); !os.IsNotExist(e) {
					t.Fatal("feedback present or inaccessible", e)
				}
			}
		})
	}
}

func TestAtomicNames(t *testing.T) {
	dir := t.TempDir()
	now := time.Date(2026, 12, 20, 10, 33, 33, 0, time.Local)
	base := filepath.Join(dir, "2026-12-20_10-33-33")
	suffixes := []string{".log", ".log.gz", ".feedback", ".log.gz.partial", ".feedback.partial", ".log.partial", ".partial"}
	names := []string{}
	for i, s := range suffixes {
		p := base
		if i > 0 {
			p += fmt.Sprintf("-%d", i)
		}
		p += s
		requireOK(t, os.WriteFile(p, []byte("keep"), 0600))
		names = append(names, p)
	}
	const n = 12
	var wg sync.WaitGroup
	all := make(chan string, n)
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func(on bool) {
			defer wg.Done()
			r, e := reserve(dir, now, on)
			if e != nil {
				t.Error(e)
				return
			}
			all <- r.stem
			if e = r.finish(nil, nil); e != nil {
				t.Error(e)
			}
		}(i%2 == 0)
	}
	wg.Wait()
	close(all)
	seen := map[string]bool{}
	for p := range all {
		if seen[p] {
			t.Fatal("reused", p)
		}
		seen[p] = true
	}
	for i := len(suffixes); i < len(suffixes)+n; i++ {
		if !seen[fmt.Sprintf("%s-%d", base, i)] {
			t.Fatal("missing", i)
		}
	}
	for _, p := range names {
		if string(readFile(t, p)) != "keep" {
			t.Fatal("overwrote", p)
		}
	}
}

func TestPartialAndFailure(t *testing.T) {
	for _, mode := range []string{"interrupted", "feedback write", "official write", "occupied final"} {
		t.Run(mode, func(t *testing.T) {
			r, e := reserve(t.TempDir(), time.Now(), true)
			requireOK(t, e)
			s, e := newSource("receiver", "cm4.raw", "")
			requireOK(t, e)
			switch mode {
			case "interrupted":
				requireOK(t, s.write(r.feedback, 9, []byte{1}))
				requireOK(t, r.official.Close())
				requireOK(t, r.feedback.Close())
			case "feedback write":
				requireOK(t, r.feedback.Close())
				fail := s.write(r.feedback, 9, []byte{1})
				if fail == nil {
					t.Fatal("expected write failure")
				}
				if e = r.finish(nil, fail); e == nil {
					t.Fatal("lost failure")
				}
			case "official write":
				if e = r.finish(errors.New("injected official failure"), nil); e == nil {
					t.Fatal("lost failure")
				}
			case "occupied final":
				requireOK(t, os.WriteFile(r.stem+".feedback", []byte("keep"), 0600))
				if e = r.finish(nil, nil); e == nil {
					t.Fatal("replaced final")
				}
				if string(readFile(t, r.stem+".feedback")) != "keep" {
					t.Fatal("overwrote")
				}
			}
			if mode != "occupied final" {
				if _, e = os.Stat(r.stem + ".feedback"); !os.IsNotExist(e) {
					t.Fatal("published failed feedback")
				}
			}
			if _, e = os.Stat(r.stem + ".feedback.partial"); e != nil {
				t.Fatal(e)
			}
			if mode == "interrupted" || mode == "official write" {
				if _, e = os.Stat(r.stem + ".log.gz"); !os.IsNotExist(e) {
					t.Fatal("unexpected official final")
				}
				return
			}
			reader, e := persistence.NewReader(r.stem + ".log.gz")
			requireOK(t, e)
			requireOK(t, reader.Close())
		})
	}
}

func decodeFields(t *testing.T, b []byte) (map[protowire.Number][]byte, map[protowire.Number]uint64) {
	t.Helper()
	v := map[protowire.Number][]byte{}
	n := map[protowire.Number]uint64{}
	for len(b) > 0 {
		tag, typ, k := protowire.ConsumeTag(b)
		if k < 0 {
			t.Fatal("bad tag")
		}
		b = b[k:]
		switch typ {
		case protowire.BytesType:
			x, k := protowire.ConsumeBytes(b)
			if k < 0 {
				t.Fatal("bad bytes")
			}
			v[tag] = x
			b = b[k:]
		case protowire.VarintType:
			x, k := protowire.ConsumeVarint(b)
			if k < 0 {
				t.Fatal("bad varint")
			}
			n[tag] = x
			b = b[k:]
		default:
			t.Fatalf("unexpected type %v", typ)
		}
	}
	return v, n
}

func TestRealUDPFeedbackAndOfficial(t *testing.T) {
	r, err := reserve(t.TempDir(), time.Now(), true)
	requireOK(t, err)
	src, err := newSource("cm4-feed", "cm4.raw", "1.0")
	requireOK(t, err)
	fb := &input{name: "feedback", address: "127.0.0.1:0", feedback: &src}
	off := &input{name: "vision", address: "127.0.0.1:0", kind: persistence.MessageSslVision2014}
	for _, in := range []*input{fb, off} {
		requireOK(t, in.open(nil))
	}
	ctx, stop := context.WithCancel(context.Background())
	defer stop()
	done := make(chan error, 1)
	go func() { done <- capture(ctx, r, []*input{fb, off}, nil) }()
	send := func(in *input, data []byte) {
		c, e := net.Dial("udp4", in.conn.LocalAddr().String())
		requireOK(t, e)
		_, e = c.Write(data)
		requireOK(t, e)
		requireOK(t, c.Close())
	}
	wait := func(in *input, n uint64) {
		until := time.Now().Add(4 * time.Second)
		for in.received.Load() != n {
			if time.Now().After(until) {
				t.Fatalf("timed out after %d on %s", in.received.Load(), in.name)
			}
			time.Sleep(time.Millisecond)
		}
	}
	earliest := time.Now().UnixNano()
	sizes := []int{0, 127, 128, 129, 20000}
	for i, n := range sizes {
		send(fb, bytes.Repeat([]byte{byte(i + 1)}, n))
		wait(fb, uint64(i+1))
		if i == 0 {
			send(off, []byte("vision"))
			wait(off, 1)
		}
	}
	latest := time.Now().UnixNano()
	stop()
	requireOK(t, <-done)
	b := readFile(t, r.stem+".feedback")
	if !bytes.Equal(b[:12], []byte("IBISFBLG\x00\x00\x00\x01")) {
		t.Fatal("header")
	}
	b = b[12:]
	var stamps []int64
	for i, n := range sizes {
		if b[0] != 1 {
			t.Fatal("kind")
		}
		length := int(binary.BigEndian.Uint32(b[1:5]))
		stamp := int64(binary.BigEndian.Uint64(b[5:13]))
		stamps = append(stamps, stamp)
		if stamp < earliest || stamp > latest {
			t.Fatal("not receive time")
		}
		strs, nums := decodeFields(t, b[13:5+length])
		payload, present := strs[10]
		if !present || !bytes.Equal(payload, bytes.Repeat([]byte{byte(i + 1)}, n)) || string(strs[1]) != "ibis-ssl.matchlog.feedback" || string(strs[3]) != "cm4.raw" || string(strs[6]) != "cm4-feed" || len(strs) != 4 || len(nums) != 3 || nums[2] != 1 || nums[4] != 1 {
			t.Fatal("wire data/identity", n)
		}
		if minor, ok := nums[5]; !ok || minor != 0 {
			t.Fatal("missing known zero minor")
		}
		b = b[5+length:]
	}
	if !bytes.Equal(b, []byte{0x7f, 0, 0, 0, 0}) {
		t.Fatal("end or trailing bytes")
	}
	reader, e := persistence.NewReader(r.stem + ".log.gz")
	requireOK(t, e)
	defer reader.Close()
	m, e := reader.ReadMessage()
	requireOK(t, e)
	if string(m.Message) != "vision" || reader.HasMessage() || m.Timestamp < stamps[0] || m.Timestamp > stamps[1] {
		t.Fatal("clock alignment or feedback leakage", m)
	}
}

func TestUnknownVersion(t *testing.T) {
	src, e := newSource("port", "unknown", "")
	requireOK(t, e)
	var buf bytes.Buffer
	requireOK(t, src.write(&buf, -17, nil))
	b := buf.Bytes()
	if int64(binary.BigEndian.Uint64(b[5:13])) != -17 {
		t.Fatal("signed time")
	}
	_, nums := decodeFields(t, b[13:])
	if _, ok := nums[4]; ok {
		t.Fatal("inferred major")
	}
	if _, ok := nums[5]; ok {
		t.Fatal("inferred minor")
	}
}
