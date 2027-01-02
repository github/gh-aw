package bytesnewbufferstringreadonly

import "bytes"

func excluded(s string) {
	read(bytes.NewBufferString(s))
}
