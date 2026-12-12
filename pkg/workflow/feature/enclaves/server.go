package enclaves

import (
	"fmt"
	"path"
	"regexp"
	"strings"
)

// Server configures an isolated job-scoped HTTP service. An omitted runtime
// selects AWF's Cloud Hypervisor default, independently of the primary sandbox.
type Server struct {
	Image            string        `json:"image"`
	Port             int           `json:"port"`
	Healthcheck      string        `json:"healthcheck"`
	ReadinessTimeout *int          `json:"readiness_timeout,omitempty"`
	WritablePaths    []string      `json:"writable_paths,omitempty"`
	Runtime          string        `json:"runtime,omitempty"`
	Receipts         bool          `json:"receipts,omitempty"`
	Limits           *ServerLimits `json:"limits,omitempty"`
}

// ServerLimits bounds the server container and brokered HTTP requests.
type ServerLimits struct {
	MemoryLimit       *string `json:"memory_limit,omitempty"`
	CPULimit          *string `json:"cpu_limit,omitempty"`
	PIDsLimit         *int    `json:"pids_limit,omitempty"`
	TmpfsLimit        *string `json:"tmpfs_limit,omitempty"`
	MaxRequests       *int    `json:"max_requests,omitempty"`
	MaxRequestBytes   *int    `json:"max_request_bytes,omitempty"`
	MaxResponseBytes  *int    `json:"max_response_bytes,omitempty"`
	RequestsPerSecond *int    `json:"requests_per_second,omitempty"`
	RequestTimeoutMS  *int    `json:"request_timeout_ms,omitempty"`
}

// HasServer reports whether a standalone HTTP service was requested.
func (c Config) HasServer() bool {
	for _, entry := range c.Entries {
		if entry != nil && entry.Server != nil {
			return true
		}
	}
	return false
}

var (
	serverImagePattern  = regexp.MustCompile(`^(?:[a-zA-Z0-9](?:[a-zA-Z0-9-]*[a-zA-Z0-9])?(?:\.[a-zA-Z0-9](?:[a-zA-Z0-9-]*[a-zA-Z0-9])?)+(?::[0-9]{1,5})?|[a-zA-Z0-9](?:[a-zA-Z0-9-]*[a-zA-Z0-9])?:[0-9]{1,5}|localhost)(?:/[a-z0-9]+(?:(?:[._]|__|[-]+)[a-z0-9]+)*)+(?::[A-Za-z0-9_][A-Za-z0-9_.-]{0,127})?@sha256:[a-f0-9]{64}$`)
	healthcheckPattern  = regexp.MustCompile(`^/[!-~]*$`)
	writablePathPattern = regexp.MustCompile(`^/[A-Za-z0-9._/-]+$`)
	systemPathPattern   = regexp.MustCompile(`^/(?:proc|sys|dev|etc|usr|bin|sbin|lib|lib64|boot|root|tmp|busybox)(?:/|$)`)
	encodedDots         = strings.NewReplacer("%2e", ".", "%2E", ".")
	serverSizePattern   = regexp.MustCompile(`^[1-9][0-9]{0,8}[bkmgBKMG]$`)
	serverCPUPattern    = regexp.MustCompile(`^[0-9]{1,2}(?:\.[0-9]{1,3})?$`)
)

// AWF checks the WHATWG-normalized pathname too. Resolve literal and encoded
// dot segments without collapsing consecutive slashes or decoding %2F.
func validHealthcheck(target string) bool {
	if len(target) > 8192 || !healthcheckPattern.MatchString(target) ||
		strings.HasPrefix(target, "//") || strings.ContainsAny(target, `#\`) {
		return false
	}
	pathname, _, _ := strings.Cut(target[1:], "?")
	segments := strings.Split(pathname, "/")
	stack := segments[:0]
	for i, segment := range segments {
		switch encodedDots.Replace(segment) {
		case "..":
			if len(stack) > 0 {
				stack = stack[:len(stack)-1]
			}
		case ".":
		default:
			stack = append(stack, segment)
			continue
		}
		if i == len(segments)-1 {
			stack = append(stack, "")
		}
	}
	return len(stack) < 2 || stack[0] != ""
}

func validateServer(index int, entry *Entry) error {
	if entry.Repos != nil || entry.Dynamic != nil || entry.Runtime != "" || entry.Image != "" ||
		entry.MemoryLimit != "" || entry.CPULimit != "" || entry.PIDsLimit != 0 ||
		entry.TmpfsLimit != "" || entry.MaxOutputBytes != 0 || entry.MaxInvocations != 0 {
		return fmt.Errorf("enclaves[%d] only supports server and optional timeout; remove repository executor settings", index)
	}
	server := entry.Server
	if (entry.serverTimeoutSet || entry.Timeout != 0) && (entry.Timeout < 1 || entry.Timeout > MaxDynamicTimeoutSeconds) {
		return fmt.Errorf("enclaves[%d].timeout must be between 1 and %d seconds", index, MaxDynamicTimeoutSeconds)
	}
	if timeout := server.ReadinessTimeout; timeout != nil && (*timeout < 1 || *timeout > 300) {
		return fmt.Errorf("enclaves[%d].server.readiness_timeout must be between 1 and 300 seconds", index)
	}
	if len(server.Image) > 500 || !serverImagePattern.MatchString(server.Image) {
		return fmt.Errorf("enclaves[%d].server.image must be a registry-qualified OCI image pinned by SHA-256 digest", index)
	}
	if server.Port < 1 || server.Port > 65535 {
		return fmt.Errorf("enclaves[%d].server.port must be between 1 and 65535", index)
	}
	if server.Runtime != "" && server.Runtime != RuntimeCloudHypervisor && server.Runtime != RuntimeDocker {
		return fmt.Errorf("enclaves[%d].server.runtime must be cloud-hypervisor or docker", index)
	}
	if !validHealthcheck(server.Healthcheck) {
		return fmt.Errorf("enclaves[%d].server.healthcheck must be an origin-relative HTTP path, such as /healthz", index)
	}
	if len(server.WritablePaths) > 8 {
		return fmt.Errorf("enclaves[%d].server.writable_paths supports at most 8 paths", index)
	}
	seen := make(map[string]bool)
	for i, p := range server.WritablePaths {
		if len(p) > 256 || !writablePathPattern.MatchString(p) || path.Clean(p) != p || systemPathPattern.MatchString(p) {
			return fmt.Errorf("enclaves[%d].server.writable_paths[%d] must be an absolute, non-system path without empty or dot segments, such as /data", index, i)
		}
		if seen[p] {
			return fmt.Errorf("enclaves[%d].server.writable_paths[%d] duplicates an earlier path; use distinct paths", index, i)
		}
		seen[p] = true
	}
	return validateServerLimits(index, server.Limits)
}

func validateServerLimits(index int, limits *ServerLimits) error {
	if limits == nil {
		return nil
	}
	for _, bound := range []struct {
		field string
		value *int
		max   int
	}{
		{"pids_limit", limits.PIDsLimit, 4096},
		{"max_requests", limits.MaxRequests, 10000},
		{"max_request_bytes", limits.MaxRequestBytes, 131072},
		{"max_response_bytes", limits.MaxResponseBytes, 262144},
		{"requests_per_second", limits.RequestsPerSecond, 100},
		{"request_timeout_ms", limits.RequestTimeoutMS, 60000},
	} {
		if bound.value != nil && (*bound.value < 1 || *bound.value > bound.max) {
			return fmt.Errorf("enclaves[%d].server.limits.%s must be between 1 and %d", index, bound.field, bound.max)
		}
	}
	if size := limits.MemoryLimit; size != nil && !serverSizePattern.MatchString(*size) {
		return fmt.Errorf("enclaves[%d].server.limits.memory_limit must be a positive Docker size such as 512m", index)
	}
	if size := limits.TmpfsLimit; size != nil && !serverSizePattern.MatchString(*size) {
		return fmt.Errorf("enclaves[%d].server.limits.tmpfs_limit must be a positive Docker size such as 64m", index)
	}
	if cpu := limits.CPULimit; cpu != nil && (!serverCPUPattern.MatchString(*cpu) || strings.Trim(*cpu, "0.") == "") {
		return fmt.Errorf("enclaves[%d].server.limits.cpu_limit must be a positive Docker CPU limit such as \"0.5\"", index)
	}
	return nil
}
