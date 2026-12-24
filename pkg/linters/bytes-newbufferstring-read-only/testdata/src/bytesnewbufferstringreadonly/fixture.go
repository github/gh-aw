package bytesnewbufferstringreadonly

import (
	b "bytes"
	"io"
	"strings"
)

type parser struct{}

func (parser) Parse(r io.Reader, name string) error { return nil }

func readAll(r io.Reader) {}

func readMany(prefix string, rs ...io.Reader) {}

func takeBuffer(buf *b.Buffer) {}

func takeWriter(w io.Writer) {}

func takeAny(v any) {}

func positives(s string) {
	readAll(b.NewBufferString(s))                             // want `bytes.NewBufferString result is only read by readAll`
	readAll((b.NewBufferString(s)))                           // want `bytes.NewBufferString result is only read by readAll`
	_ = parser{}.Parse(b.NewBufferString(s), "")              // want `only read by Parse`
	readMany("x", b.NewBufferString(s), strings.NewReader(s)) // want `only read by readMany`
}

func negatives(s string) {
	buf := b.NewBufferString(s)
	readAll(buf)
	takeBuffer(b.NewBufferString(s))
	takeWriter(b.NewBufferString(s))
	takeAny(b.NewBufferString(s))
	readAll(strings.NewReader(s))
	readAll(b.NewBufferString(s)) //nolint:bytesnewbufferstringreadonly // intentional
}

func returned(s string) io.Reader {
	return b.NewBufferString(s)
}
