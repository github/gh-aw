package a

import "os"

func testFile() {
	defer func() {}()
	os.Exit(1)
}
