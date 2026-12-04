package dotimports

import (
	. "log"
	. "os"
)

func f() {
	defer func() {}()
	(Exit)(1)    // want "os.Exit after defer skips deferred cleanup"
	Fatal("bad") // want "log.Fatal after defer skips deferred cleanup"
}
