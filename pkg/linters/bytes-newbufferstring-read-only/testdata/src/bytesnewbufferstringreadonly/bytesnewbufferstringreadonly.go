package bytesnewbufferstringreadonly

import (
	b "bytes"
	"io"
)

type readerAlias = io.Reader
type otherReader interface{ Read([]byte) (int, error) }
type handler struct{}

func (handler) read(io.Reader)   {}
func read(io.Reader)             {}
func readAlias(readerAlias)      {}
func readOther(otherReader)      {}
func readMany(int, ...io.Reader) {}
func write(io.Writer)            {}
func buffer(*b.Buffer)           {}
func anything(any)               {}

func check(s string, h handler, f func(io.Reader)) *b.Buffer {
	read(b.NewBufferString(s))                              // want `bytes.NewBufferString passed to io.Reader`
	read((b.NewBufferString(s)))                            // want `bytes.NewBufferString passed to io.Reader`
	(h.read)((b.NewBufferString)(s))                        // want `bytes.NewBufferString passed to io.Reader`
	(handler.read)(h, b.NewBufferString(s))                 // want `bytes.NewBufferString passed to io.Reader`
	f(b.NewBufferString(s))                                 // want `bytes.NewBufferString passed to io.Reader`
	readAlias(b.NewBufferString(s))                         // want `bytes.NewBufferString passed to io.Reader`
	readMany(1, b.NewBufferString(s), b.NewBufferString(s)) // want `bytes.NewBufferString passed to io.Reader` `bytes.NewBufferString passed to io.Reader`
	read(b.NewBufferString(s))                              //nolint:bytesnewbufferstringreadonly
	write(b.NewBufferString(s))
	buffer(b.NewBufferString(s))
	anything(b.NewBufferString(s))
	readOther(b.NewBufferString(s))
	stored := b.NewBufferString(s)
	read(stored)
	readMany(1, []io.Reader{b.NewBufferString(s)}...)
	return b.NewBufferString(s)
}
