package bytesnewbufferstringreadonly

import . "bytes"

func dot(s string) {
	read(NewBufferString(s)) // want `bytes.NewBufferString passed to io.Reader`
}
