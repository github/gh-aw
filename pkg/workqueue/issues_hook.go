//go:build !js && !wasm

package workqueue

import "context"

// IssueProjection is the outcome of one best-effort Issue projection pass.
type IssueProjection struct {
	Created   int      `json:"created"`
	Commented int      `json:"commented"`
	Closed    int      `json:"closed"`
	Updated   int      `json:"updated"`
	Warnings  []string `json:"warnings"`
}

// projectIssues projects the queue onto Issues after a publication. state is the
// published projection, or nil to load the queue. It never fails the caller:
// failures become warnings. Nil until the Issue projector is linked.
var projectIssues func(ctx context.Context, runtime *Runtime, client GitHub, policy *PolicyEnv, state *Projection) IssueProjection
