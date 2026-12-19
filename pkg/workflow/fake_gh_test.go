package workflow

import (
	"github.com/github/gh-aw/pkg/testutil"
	"os"
	"testing"
)

func fakeGHBin(t *testing.T, script string) {
	t.Helper()
	testutil.FakeGHBin(t, os.Getenv("PATH"), script)
}
