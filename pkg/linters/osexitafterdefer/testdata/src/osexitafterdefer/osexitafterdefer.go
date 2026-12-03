package osexitafterdefer

import (
	"log"
	"os"
)

func cleanup() {}

func badExit() {
	defer cleanup()
	os.Exit(1) // want `os.Exit called after defer`
}

func badFatal() {
	defer cleanup()
	log.Fatalf("boom %d", 1) // want `log.Fatalf called after defer`
}

func goodNoDefer() {
	os.Exit(1)
}

func goodNestedClosure() {
	defer cleanup()
	f := func() {
		os.Exit(1)
	}
	_ = f
}
