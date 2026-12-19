package actioncache

import "context"

// SetLookupForTesting replaces upstream resolution before the resolver is shared.
func (r *ActionResolver) SetLookupForTesting(lookup func(context.Context, string, string) (string, error)) {
	r.lookup = lookup
}

// MarkFailedForTesting seeds a failed resolution without a network request.
func (r *ActionResolver) MarkFailedForTesting(key string, err error) {
	r.markFailed(key, err)
}

// SetReachabilityForTesting replaces commit queries before the resolver is shared.
func (r *ActionResolver) SetReachabilityForTesting(api func(context.Context, string, string) (string, error)) {
	r.ghAPI = api
}
