package enclaves

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

// ServerConfig describes a standalone, job-scoped HTTP service.
type ServerConfig struct {
	Image            string        `json:"image"`
	Port             int           `json:"port"`
	Healthcheck      string        `json:"healthcheck"`
	Sensitivity      string        `json:"sensitivity,omitempty"`
	ReadinessTimeout int           `json:"readiness_timeout,omitempty"`
	WritablePaths    []string      `json:"writable_paths,omitempty"`
	Runtime          string        `json:"runtime,omitempty"`
	Receipts         bool          `json:"receipts,omitempty"`
	Limits           *ServerLimits `json:"limits,omitempty"`
}

// ServerLimits bounds the service and the requests forwarded to it.
type ServerLimits struct {
	MemoryLimit       string `json:"memory_limit,omitempty"`
	CPULimit          string `json:"cpu_limit,omitempty"`
	PIDsLimit         int    `json:"pids_limit,omitempty"`
	TmpfsLimit        string `json:"tmpfs_limit,omitempty"`
	MaxRequests       int    `json:"max_requests,omitempty"`
	MaxRequestBytes   int    `json:"max_request_bytes,omitempty"`
	MaxResponseBytes  int    `json:"max_response_bytes,omitempty"`
	RequestsPerSecond int    `json:"requests_per_second,omitempty"`
	RequestTimeoutMS  int    `json:"request_timeout_ms,omitempty"`
}

// AWFConfig omits the compiler-only policy from the copy sent to AWF.
func (s ServerConfig) AWFConfig() ServerConfig {
	s.Sensitivity = ""
	return s
}

var (
	serverImagePattern        = regexp.MustCompile(`^(?:[a-zA-Z0-9](?:[a-zA-Z0-9-]*[a-zA-Z0-9])?(?:\.[a-zA-Z0-9](?:[a-zA-Z0-9-]*[a-zA-Z0-9])?)+(?::[0-9]{1,5})?|[a-zA-Z0-9](?:[a-zA-Z0-9-]*[a-zA-Z0-9])?:[0-9]{1,5}|localhost)/[a-z0-9]+(?:(?:[._]|__|[-]+)[a-z0-9]+)*(?:/[a-z0-9]+(?:(?:[._]|__|[-]+)[a-z0-9]+)*)*(?::[A-Za-z0-9_][A-Za-z0-9_.-]{0,127})?@sha256:[a-f0-9]{64}$`)
	serverHealthcheckPattern  = regexp.MustCompile(`^/[!-~]*$`)
	serverWritablePathPattern = regexp.MustCompile(`^(/[A-Za-z0-9._-]+)+$`)
	serverReservedPathPattern = regexp.MustCompile(`^/(proc|sys|dev|etc|usr|bin|sbin|lib|lib64|boot|root|tmp|busybox)(/|$)|/\.\.?(/|$)`)
	serverSizePattern         = regexp.MustCompile(`^[1-9][0-9]{0,8}[bkmgBKMG]$`)
	serverCPUPattern          = regexp.MustCompile(`^[0-9]{1,2}(\.[0-9]{1,3})?$`)
)

func validateServer(index int, entry *Entry) error {
	if entry.Repos != nil || entry.Dynamic != nil || entry.Runtime != "" || entry.Image != "" ||
		entry.MemoryLimit != "" || entry.CPULimit != "" || entry.PIDsLimit != 0 || entry.TmpfsLimit != "" ||
		entry.MaxOutputBytes != 0 || entry.MaxInvocations != 0 {
		return fmt.Errorf("enclaves[%d]: only server and timeout are supported for server entries", index)
	}
	if entry.Timeout < 0 || entry.Timeout > MaxDynamicTimeoutSeconds {
		return fmt.Errorf("enclaves[%d].timeout must be between 1 and %d seconds", index, MaxDynamicTimeoutSeconds)
	}
	s := entry.Server
	if len(s.Image) > 500 || !serverImagePattern.MatchString(s.Image) {
		return fmt.Errorf("enclaves[%d].server.image must be a registry-qualified OCI image pinned by SHA-256 digest", index)
	}
	if s.Port < 1 || s.Port > 65535 {
		return fmt.Errorf("enclaves[%d].server.port must be between 1 and 65535", index)
	}
	// The runner expands release artifact paths in the same double-quoted JSON argument.
	if len(s.Healthcheck) > 8192 || !serverHealthcheckPattern.MatchString(s.Healthcheck) || strings.HasPrefix(s.Healthcheck, "//") || strings.ContainsAny(s.Healthcheck, "#\\\"`") || strings.Contains(s.Healthcheck, "${") || normalizedServerPathStartsWithDoubleSlash(s.Healthcheck) {
		return fmt.Errorf("enclaves[%d].server.healthcheck must be an origin-relative path such as /health", index)
	}
	switch s.Sensitivity {
	case "public", "trusted", "internal", "confidential", "sealed":
	default:
		return fmt.Errorf("enclaves[%d].server.sensitivity must be public, trusted, internal, confidential, or sealed", index)
	}
	if s.Runtime != "" && s.Runtime != RuntimeCloudHypervisor && s.Runtime != RuntimeDocker {
		return fmt.Errorf("enclaves[%d].server.runtime must be cloud-hypervisor or docker", index)
	}
	if s.ReadinessTimeout < 0 || s.ReadinessTimeout > 300 {
		return fmt.Errorf("enclaves[%d].server.readiness_timeout must be between 1 and 300 seconds", index)
	}
	if len(s.WritablePaths) > 8 {
		return fmt.Errorf("enclaves[%d].server.writable_paths supports at most 8 paths", index)
	}
	seen := make(map[string]bool, len(s.WritablePaths))
	for i, path := range s.WritablePaths {
		if len(path) > 256 || !serverWritablePathPattern.MatchString(path) || serverReservedPathPattern.MatchString(path) || seen[path] {
			return fmt.Errorf("enclaves[%d].server.writable_paths[%d] must be a unique absolute path outside reserved directories, without traversal", index, i)
		}
		seen[path] = true
	}
	if s.Limits != nil {
		return s.Limits.validate(index, entry.IsCloudHypervisor())
	}
	return nil
}

func normalizedServerPathStartsWithDoubleSlash(healthcheck string) bool {
	path, _, _ := strings.Cut(healthcheck, "?")
	var segments []string
	for segment := range strings.SplitSeq(strings.TrimPrefix(path, "/"), "/") {
		dot := strings.ReplaceAll(strings.ToLower(segment), "%2e", ".")
		switch dot {
		case ".":
		case "..":
			if len(segments) > 0 {
				segments = segments[:len(segments)-1]
			}
		default:
			segments = append(segments, segment)
		}
	}
	return len(segments) > 1 && segments[0] == ""
}

func (l ServerLimits) validate(index int, vm bool) error {
	const mib = 1 << 20
	memory, ok := serverSizeBytes(l.MemoryLimit, 512*mib)
	if !ok {
		return fmt.Errorf("enclaves[%d].server.limits.memory_limit must be a positive size such as 512m", index)
	}
	tmpfs, ok := serverSizeBytes(l.TmpfsLimit, 64*mib)
	if !ok {
		return fmt.Errorf("enclaves[%d].server.limits.tmpfs_limit must be a positive size such as 64m", index)
	}
	if l.CPULimit != "" {
		cpu, err := strconv.ParseFloat(l.CPULimit, 64)
		if err != nil || !serverCPUPattern.MatchString(l.CPULimit) || cpu <= 0 {
			return fmt.Errorf("enclaves[%d].server.limits.cpu_limit must be a positive decimal such as \"0.5\"", index)
		}
		if vm && (cpu < 0.01 || cpu > 8) {
			return fmt.Errorf("enclaves[%d].server.limits.cpu_limit must be between 0.01 and 8 for cloud-hypervisor", index)
		}
	}
	if vm {
		if memory%mib != 0 || memory < 256*mib || memory > 8192*mib {
			return fmt.Errorf("enclaves[%d].server.limits.memory_limit must be 256–8192 whole MiB for cloud-hypervisor", index)
		}
		if tmpfs > memory/2 {
			return fmt.Errorf("enclaves[%d].server.limits.tmpfs_limit must not exceed half of memory_limit for cloud-hypervisor", index)
		}
	}
	for _, limit := range []struct {
		name       string
		value, max int
	}{
		{"pids_limit", l.PIDsLimit, 4096},
		{"max_requests", l.MaxRequests, 10000},
		{"max_request_bytes", l.MaxRequestBytes, 131072},
		{"max_response_bytes", l.MaxResponseBytes, 262144},
		{"requests_per_second", l.RequestsPerSecond, 100},
		{"request_timeout_ms", l.RequestTimeoutMS, 60000},
	} {
		if limit.value < 0 || limit.value > limit.max {
			return fmt.Errorf("enclaves[%d].server.limits.%s must be between 1 and %d", index, limit.name, limit.max)
		}
	}
	return nil
}

func serverSizeBytes(size string, fallback int64) (int64, bool) {
	if size == "" {
		return fallback, true
	}
	if !serverSizePattern.MatchString(size) {
		return 0, false
	}
	n, err := strconv.ParseInt(size[:len(size)-1], 10, 64)
	if err != nil {
		return 0, false
	}
	switch size[len(size)-1] {
	case 'g', 'G':
		return n << 30, true
	case 'm', 'M':
		return n << 20, true
	case 'k', 'K':
		return n << 10, true
	default:
		return n, true
	}
}
