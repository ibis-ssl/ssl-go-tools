package main

import (
	"encoding/binary"
	"fmt"
	"io"
	"strconv"
	"strings"
	"unicode/utf8"

	"google.golang.org/protobuf/encoding/protowire"
)

type feedbackSource struct {
	id, format string
	version    []uint32 // nil if the producer's wire version was not specified
}

func newSource(id, format, version string) (feedbackSource, error) {
	s := feedbackSource{id: id, format: format}
	if id == "" || strings.TrimSpace(id) != id || !utf8.ValidString(id) || (format != "cm4.raw" && format != "unknown") {
		return s, fmt.Errorf("feedback needs a nonempty UTF-8 source ID with no surrounding whitespace, and cm4.raw or unknown format")
	}
	if version != "" {
		parts := strings.Split(version, ".")
		if len(parts) != 2 || format == "unknown" {
			return s, fmt.Errorf("feedback version must be major.minor for a known format")
		}
		for _, part := range parts {
			n, err := strconv.ParseUint(part, 10, 32)
			if err != nil {
				return s, fmt.Errorf("feedback version: %w", err)
			}
			s.version = append(s.version, uint32(n))
		}
	}
	return s, nil
}

func feedbackHeader(w io.Writer) error {
	_, err := w.Write([]byte("IBISFBLG\x00\x00\x00\x01"))
	return err
}
func feedbackEnd(w io.Writer) error {
	_, err := w.Write([]byte{0x7f, 0, 0, 0, 0})
	return err
}

// The CM4 input does not carry an authoritative team, robot number or source clock.
// Keep the datagram unchanged, including the presence of a zero-length payload.
func (s feedbackSource) write(w io.Writer, timestamp int64, data []byte) error {
	b := make([]byte, 13, 96+len(s.id)+len(data))
	b[0] = 1
	binary.BigEndian.PutUint64(b[5:13], uint64(timestamp))
	str := func(tag protowire.Number, value string) {
		b = protowire.AppendString(protowire.AppendTag(b, tag, protowire.BytesType), value)
	}
	num := func(tag protowire.Number, value uint64) {
		b = protowire.AppendVarint(protowire.AppendTag(b, tag, protowire.VarintType), value)
	}
	str(1, "ibis-ssl.matchlog.feedback")
	num(2, 1)
	str(3, s.format)
	if s.version != nil {
		num(4, uint64(s.version[0]))
		num(5, uint64(s.version[1]))
	}
	str(6, s.id)
	b = protowire.AppendBytes(protowire.AppendTag(b, 10, protowire.BytesType), data)
	binary.BigEndian.PutUint32(b[1:5], uint32(len(b)-5))
	_, err := w.Write(b)
	return err
}
