package a

import (
	"io"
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

func loggerMethods() {
	l := logger.New(io.Discard, "", 0)
	defer cleanup()
	l.Fatal("bad")
	l.Fatalf("%s", "bad")
	l.Fatalln("bad")
	logger.Default().Fatal("bad")
	(*logger.Logger).Fatal(l, "bad")
	fatal := l.Fatal
	fatal("bad")
}

func functionAliases() {
	exit := process.Exit
	fatal := logger.Fatal
	var fatalf = logger.Fatalf
	fatalln := logger.Fatalln
	defer cleanup()
	(exit)(1)           // want "os.Exit after defer skips deferred cleanup"
	fatal("bad")        // want "log.Fatal after defer skips deferred cleanup"
	fatalf("%s", "bad") // want "log.Fatalf after defer skips deferred cleanup"
	fatalln("bad")      // want "log.Fatalln after defer skips deferred cleanup"
}

func mutableAlias() {
	exit := process.Exit
	exit = func(int) {}
	defer cleanup()
	exit(1)
}
