package workflow

import (
	"github.com/github/gh-aw/pkg/testutil"
	"testing"
)

func fakeGHBin(t *testing.T, script string) {
	t.Helper()
	testutil.FakeGHBin(t, script)
}
