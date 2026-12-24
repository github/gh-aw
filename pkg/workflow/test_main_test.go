//go:build !integration

package workflow

import (
	"context"
	"errors"
	"net/http"
	"testing"
	"time"

	"github.com/github/gh-aw/pkg/workflow/actioncache"
	"go.uber.org/goleak"
)

// TestMain enforces goroutine-leak detection for all unit tests in the workflow package.
func TestMain(m *testing.M) {
	// Reachability tests inject per-resolver responses; all other tests stay offline.
	newCompilerActionResolver = func(cache *actioncache.ActionCache, host string) *actioncache.ActionResolver {
		r := actioncache.NewActionResolverForHost(cache, host)
		r.SetReachabilityForTesting(func(context.Context, string, string) (string, error) {
			return "", errors.New("commit reachability network disabled in unit tests")
		})
		return r
	}
	// Unrelated compiler tests must not depend on live release metadata or the
	// current age of default engine versions. Cooldown tests inject HTTP responses.
	engineReleaseTimeLookup = func(c releaseLookup, endpoint, packageName, version string) (time.Time, error) {
		if c.engineReleaseClient != nil {
			return c.fetchEngineReleaseTime(endpoint, packageName, version)
		}
		return time.Date(2020, 1, 1, 0, 0, 0, 0, time.UTC), nil
	}
	goleak.VerifyTestMain(workflowTestMain{m},
		goleak.IgnoreAnyFunction("net/http.(*http2ClientConn).readLoop"),
		goleak.IgnoreAnyFunction("net/http.(*http2clientConnReadLoop).run"),
	)
}

type workflowTestMain struct {
	goleak.TestingM
}

func (m workflowTestMain) Run() int {
	code := m.TestingM.Run()
	// Catalog downloads share the default transport; close its idle connections
	// before goleak checks for goroutines that outlive the test suite.
	http.DefaultClient.CloseIdleConnections()
	return code
}
