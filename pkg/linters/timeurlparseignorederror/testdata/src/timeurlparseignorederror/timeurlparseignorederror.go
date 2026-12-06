package timeurlparseignorederror

import (
	"net/url"
	"time"
)

func badTimeParse(s string) time.Time {
	t, _ := time.Parse(time.RFC3339, s) // want `error return from time\.Parse is discarded`
	return t
}

func badTimeParseInLocation(s string) {
	time.ParseInLocation(time.RFC3339, s, time.UTC) // want `error return from time\.ParseInLocation is discarded`
}

func badURLParse(s string) {
	url.Parse(s) // want `error return from net/url\.Parse is discarded`
}

func suppressed(s string) {
	url.Parse(s) //nolint:timeurlparseignorederror
}

func good(s string) (time.Time, error) {
	return time.Parse(time.RFC3339, s)
}

func goodURL(s string) (*url.URL, error) {
	u, err := url.Parse(s)
	return u, err
}
