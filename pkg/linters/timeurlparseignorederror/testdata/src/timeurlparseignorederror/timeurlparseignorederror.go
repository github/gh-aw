package timeurlparseignorederror

import (
	"net/url"
	"time"
)

func bad() {
	_, _ = time.Parse(time.RFC3339, "2024-01-01T00:00:00Z")                     // want `error return from time\.Parse is discarded`
	_, _ = time.ParseInLocation(time.RFC3339, "2024-01-01T00:00:00Z", time.UTC) // want `error return from time\.ParseInLocation is discarded`
	_, _ = url.Parse("https://example.com")                                     // want `error return from net/url\.Parse is discarded`
}

func badBareCalls() {
	time.Parse(time.RFC3339, "2024-01-01T00:00:00Z")                       // want `error return from time\.Parse is discarded`
	(time.ParseInLocation(time.RFC3339, "2024-01-01T00:00:00Z", time.UTC)) // want `error return from time\.ParseInLocation is discarded`
	url.Parse("https://example.com")                                       // want `error return from net/url\.Parse is discarded`
}

func good() {
	_, err := time.Parse(time.RFC3339, "2024-01-01T00:00:00Z")
	if err != nil {
		return
	}
	_, err = time.ParseInLocation(time.RFC3339, "2024-01-01T00:00:00Z", time.UTC)
	if err != nil {
		return
	}
	_, err = url.Parse("https://example.com")
	if err != nil {
		return
	}
}

func suppressed() {
	//nolint:timeurlparseignorederror
	_, _ = time.Parse(time.RFC3339, "2024-01-01T00:00:00Z")
	_, _ = url.Parse("https://example.com") //nolint:timeurlparseignorederror
}
