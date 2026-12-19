package workflow

import (
	"os"
	"testing"

	"github.com/github/gh-aw/pkg/testutil"
)

func fakeGHBin(t *testing.T, script string) {
	t.Helper()
	testutil.FakeGHBin(t, os.Getenv("PATH"), script)
}
