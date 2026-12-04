package a

import (
	logger "log"
	process "os"
)

func cleanup() {}

func exits() {
	process.Exit(1)
	defer cleanup()
	process.Exit(1)            // want "os.Exit after defer skips deferred cleanup"
	logger.Fatal("bad")        // want "log.Fatal after defer skips deferred cleanup"
	logger.Fatalf("%s", "bad") // want "log.Fatalf after defer skips deferred cleanup"
	(logger.Fatalln)("bad")    // want "log.Fatalln after defer skips deferred cleanup"
	logger.Print("not fatal")
	process.Exit(2) //nolint:osexitafterdefer
}

func scopes() {
	func() {
		defer cleanup()
		process.Exit(1) // want "os.Exit after defer skips deferred cleanup"
	}()
	process.Exit(1)
	defer cleanup()
	func() { process.Exit(1) }()
	process.Exit(1) // want "os.Exit after defer skips deferred cleanup"
}

func firstDeferredCall() {
	defer process.Exit(1)
}

func withArgument() int { return 1 }

func deferredCalls() {
	defer process.Exit(withArgument())
	defer logger.Fatal("bad") // want "log.Fatal after defer skips deferred cleanup"
}

type fake struct{}

func (fake) Fatal(...any) {}
func unrelated() {
	defer cleanup()
	fake{}.Fatal("not log.Fatal")
}
