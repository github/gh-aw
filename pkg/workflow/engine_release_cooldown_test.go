//go:build !integration

package workflow

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/github/gh-aw/pkg/constants"
	"github.com/github/gh-aw/pkg/workflow/feature/workflowpolicy"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type engineReleaseRoundTripper func(*http.Request) (*http.Response, error)

func (f engineReleaseRoundTripper) RoundTrip(request *http.Request) (*http.Response, error) {
	return f(request)
}

func engineReleaseResponse(body string, status int) *http.Response {
	return &http.Response{StatusCode: status, Body: io.NopCloser(strings.NewReader(body)), Header: http.Header{}}
}

func newCooldownTestCompiler() *Compiler {
	c := NewCompiler(WithSkipValidation(true))
	c.engineReleaseClient = &http.Client{Transport: engineReleaseRoundTripper(func(request *http.Request) (*http.Response, error) {
		timestamp := "2020-01-01T00:00:00Z"
		if request.URL.Host == "api.github.com" {
			tag := request.URL.Path[strings.LastIndex(request.URL.Path, "/")+1:]
			body, _ := json.Marshal(map[string]any{"tag_name": tag, "published_at": timestamp})
			return engineReleaseResponse(string(body), http.StatusOK), nil
		}
		name := strings.TrimPrefix(request.URL.Path, "/")
		versions := map[string]string{
			string(constants.DefaultClaudeCodeVersion): timestamp,
			string(constants.DefaultCodexVersion):      timestamp,
			string(constants.DefaultGeminiVersion):     timestamp,
			string(constants.DefaultPiVersion):         timestamp,
			"1.2.3":                                    timestamp,
		}
		body, _ := json.Marshal(map[string]any{"name": name, "time": versions})
		return engineReleaseResponse(string(body), http.StatusOK), nil
	})}
	return c
}

func TestEngineReleaseCooldownMetadata(t *testing.T) {
	now := time.Date(2026, 1, 10, 0, 0, 0, 0, time.UTC)
	for _, test := range []struct {
		name    string
		body    string
		status  int
		young   bool
		warning bool
	}{
		{"old", `{"tag_name":"v1.2.3","published_at":"2026-01-01T00:00:00Z"}`, 200, false, false},
		{"boundary", `{"tag_name":"v1.2.3","published_at":"2026-01-07T00:00:00Z"}`, 200, false, false},
		{"young", `{"tag_name":"v1.2.3","published_at":"2026-01-08T00:00:00Z"}`, 200, true, false},
		{"wrong-tag", `{"tag_name":"v9.9.9","published_at":"2026-01-01T00:00:00Z"}`, 200, false, true},
		{"draft", `{"tag_name":"v1.2.3","published_at":"2026-01-01T00:00:00Z","draft":true}`, 200, false, true},
		{"missing-time", `{"tag_name":"v1.2.3"}`, 200, false, true},
		{"invalid-time", `{"tag_name":"v1.2.3","published_at":"yesterday"}`, 200, false, true},
		{"future-time", `{"tag_name":"v1.2.3","published_at":"2026-01-11T00:00:00Z"}`, 200, false, true},
		{"malformed-json", `{`, 200, false, true},
		{"unreachable", "", 503, false, true},
		{"not-found", "", 404, false, true},
		{"rate-limit", "", 429, false, true},
		{"oversize", strings.Repeat("x", 8*1024*1024+1), 200, false, true},
	} {
		t.Run(test.name, func(t *testing.T) {
			c := NewCompiler()
			c.engineReleaseNow = func() time.Time { return now }
			calls := 0
			c.engineReleaseClient = &http.Client{Transport: engineReleaseRoundTripper(func(request *http.Request) (*http.Response, error) {
				calls++
				assert.Equal(t, "https://api.github.com/repos/github/copilot-cli/releases/tags/v1.2.3", request.URL.String())
				assert.Empty(t, request.Header.Get("Authorization"))
				_, deadline := request.Context().Deadline()
				assert.True(t, deadline)
				return engineReleaseResponse(test.body, test.status), nil
			})}
			data := &WorkflowData{Engine: &EngineConfig{ID: "copilot", Version: "v1.2.3"}}
			output := captureStderrOutput(t, func() {
				for range 2 {
					err := c.standaloneSteps().validateEngineReleaseCooldowns(c.engineBinding, data, "workflow.md")
					if test.young {
						require.ErrorContains(t, err, "3-day cooldown")
					} else {
						require.NoError(t, err)
					}
				}
			})
			assert.Equal(t, 1, calls, "successes and failures are cached")
			if test.warning {
				assert.Equal(t, 1, c.BatchReport().WarningCount)
				assert.Contains(t, output, "validate the release age manually")
				diagnostics := c.BatchReport().Diagnostics
				require.Len(t, diagnostics, 1)
				assert.Equal(t, "workflow.md", diagnostics[0].Path)
				assert.Equal(t, "warning", diagnostics[0].Level)
				assert.Contains(t, diagnostics[0].Message, "every applicable engine.cooldown setting")
				assert.Contains(t, diagnostics[0].Message, "https://api.github.com/repos/github/copilot-cli/releases/tags/v1.2.3")
				assert.Contains(t, diagnostics[0].Message, "pin engine.version")
				if test.status != http.StatusOK {
					assert.Contains(t, diagnostics[0].Message, fmt.Sprintf("HTTP %d", test.status))
				}
			} else {
				assert.Zero(t, c.BatchReport().WarningCount)
				assert.Empty(t, c.BatchReport().Diagnostics)
			}
		})
	}
}

func TestEngineReleaseCooldownCacheDoesNotSerializeLookups(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		cache := &engineReleaseCache{}
		release := make(chan struct{})
		var first, second atomic.Int32
		client := &http.Client{Transport: engineReleaseRoundTripper(func(req *http.Request) (*http.Response, error) {
			if strings.HasSuffix(req.URL.Path, "/v1.2.4") {
				second.Add(1)
				return engineReleaseResponse(`{"tag_name":"v1.2.4","published_at":"2026-01-09T00:00:00Z"}`, http.StatusOK), nil
			}
			first.Add(1)
			<-release
			return engineReleaseResponse(`{"tag_name":"v1.2.3","published_at":"2026-01-09T00:00:00Z"}`, http.StatusOK), nil
		})}
		check := func(version string) {
			c := NewCompiler()
			c.engineReleaseCache = cache
			c.engineReleaseClient = client
			c.engineReleaseNow = func() time.Time { return time.Date(2026, 1, 10, 0, 0, 0, 0, time.UTC) }
			data := &WorkflowData{Engine: &EngineConfig{ID: "copilot", Version: version}}
			assert.ErrorContains(t, c.standaloneSteps().validateEngineReleaseCooldowns(c.engineBinding, data, "workflow.md"), "3-day cooldown")
		}
		for range 8 {
			go check("1.2.3")
		}
		synctest.Wait()
		go check("1.2.4")
		synctest.Wait()
		assert.Equal(t, int32(1), second.Load(), "unrelated release waited for the first request")
		close(release)
		synctest.Wait()
		assert.Equal(t, int32(1), first.Load(), "concurrent checks must share a single fetch")
	})
}

func TestEngineReleaseCooldownIndependentCancellation(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		cache := &engineReleaseCache{}
		target := engineReleaseTarget{version: "1.2.3", endpoint: "https://api.github.com/releases/tags/v1.2.3"}
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		leader := &Compiler{resolver: resolver{operation: operation{ctx: ctx, compilerServices: compilerServices{engineReleaseCache: cache}}}}
		leader.engineReleaseClient = &http.Client{Transport: engineReleaseRoundTripper(func(req *http.Request) (*http.Response, error) {
			<-req.Context().Done()
			return nil, req.Context().Err()
		})}
		go leader.standaloneSteps().engineReleaseMetadata(target, false)
		synctest.Wait()
		waitCtx, stopWaiting := context.WithCancel(t.Context())
		waiter := &Compiler{resolver: resolver{operation: operation{ctx: waitCtx, compilerServices: compilerServices{engineReleaseCache: cache}}}}
		waited := make(chan error, 1)
		go func() { waited <- waiter.standaloneSteps().engineReleaseMetadata(target, false).err }()
		synctest.Wait()
		stopWaiting()
		synctest.Wait()
		select {
		case err := <-waited:
			require.ErrorIs(t, err, context.Canceled)
		default:
			t.Error("canceled waiter is still blocked on the leader")
		}

		follower := &Compiler{resolver: resolver{operation: operation{compilerServices: compilerServices{engineReleaseCache: cache}}}}
		follower.engineReleaseClient = &http.Client{Transport: engineReleaseRoundTripper(func(*http.Request) (*http.Response, error) {
			return engineReleaseResponse(`{"tag_name":"v1.2.3","published_at":"1999-01-01T00:00:00Z"}`, http.StatusOK), nil
		})}
		go func() {
			metadata := follower.standaloneSteps().engineReleaseMetadata(target, false)
			assert.NoError(t, metadata.err)
			assert.Equal(t, 1999, metadata.published.Year())
		}()
		synctest.Wait()
		cancel()
	})
}

func TestEngineReleaseCooldownCachePolicyAndExpiry(t *testing.T) {
	c := NewCompiler()
	now := time.Date(2026, 1, 10, 0, 0, 0, 0, time.UTC)
	c.engineReleaseNow = func() time.Time { return now }
	calls := 0
	c.engineReleaseClient = &http.Client{Transport: engineReleaseRoundTripper(func(*http.Request) (*http.Response, error) {
		calls++
		return engineReleaseResponse(`{"tag_name":"v1.2.3","published_at":"2026-01-07T00:00:00Z"}`, 200), nil
	})}
	days := 3
	data := &WorkflowData{Engine: &EngineConfig{ID: "copilot", Version: "1.2.3", Cooldown: &days}}
	require.NoError(t, c.standaloneSteps().validateEngineReleaseCooldowns(c.engineBinding, data, "first.md"))
	days = 7
	require.Error(t, c.standaloneSteps().validateEngineReleaseCooldowns(c.engineBinding, data, "second.md"))
	assert.Equal(t, 1, calls, "cache must not remember a successful policy decision")
	days = math.MaxInt
	require.Error(t, c.standaloneSteps().validateEngineReleaseCooldowns(c.engineBinding, data, "second.md"), "days must not overflow a duration")
	now = now.Add(4 * 24 * time.Hour)
	days = 7
	require.NoError(t, c.standaloneSteps().validateEngineReleaseCooldowns(c.engineBinding, data, "third.md"))
	assert.Equal(t, 2, calls, "expired metadata is refreshed")
}

func TestEngineReleaseCooldownSkippedLookups(t *testing.T) {
	for _, test := range []struct {
		name    string
		config  EngineConfig
		offline bool
		editor  bool
		warn    bool
	}{
		{"zero", EngineConfig{ID: "copilot", Version: "1.2.3", Cooldown: new(int)}, false, false, false},
		{"zero-offline", EngineConfig{ID: "copilot", Version: "1.2.3", Cooldown: new(int)}, true, false, false},
		{"expression", EngineConfig{ID: "copilot", Version: "${{ inputs.version }}"}, false, false, false},
		{"tag", EngineConfig{ID: "codex", Version: "latest"}, false, false, false},
		{"range", EngineConfig{ID: "codex", Version: "^1.2.3"}, false, false, false},
		{"command", EngineConfig{ID: "copilot", Version: "1.2.3", Command: "custom"}, false, false, false},
		{"offline", EngineConfig{ID: "copilot", Version: "1.2.3"}, true, false, true},
		{"editor", EngineConfig{ID: "copilot", Version: "1.2.3"}, false, true, true},
	} {
		t.Run(test.name, func(t *testing.T) {
			c := NewCompiler()
			c.verifyAuthorization = test.offline
			calls := 0
			c.engineReleaseClient = &http.Client{Transport: engineReleaseRoundTripper(func(*http.Request) (*http.Response, error) {
				calls++
				return nil, errors.New("unexpected lookup")
			})}
			output := captureStderrOutput(t, func() {
				c.stringInput = test.editor
				require.NoError(t, c.standaloneSteps().validateEngineReleaseCooldowns(c.engineBinding, &WorkflowData{Engine: &test.config}, "workflow.md"))
			})
			if test.warn {
				assert.Contains(t, output, "validate the release age manually")
			} else {
				assert.Empty(t, output)
			}
			assert.Zero(t, calls)
			assert.Nil(t, c.engineReleaseCache, "offline and zero must not populate or poison metadata caches")
		})
	}
}

func TestEngineReleaseCooldownNPMAndDefaults(t *testing.T) {
	for _, id := range []string{"copilot", "claude", "codex", "pi", "gemini", "custom"} {
		t.Run(id, func(t *testing.T) {
			c := NewCompiler()
			data := &WorkflowData{Engine: &EngineConfig{ID: id}}
			if id == "custom" {
				data.EngineDefinitions.ByID = map[string]*EngineDefinition{id: {ID: id, Behaviors: &EngineBehaviorDefinition{Installation: &EngineInstallationDefinition{
					PackageManager: "npm", PackageName: "@example/custom", Version: "1.2.3",
				}}}}
			}
			calls := 0
			versionsSeen := make(chan string, 1)
			packagesSeen := make(chan string, 1)
			expectedPackage := map[string]string{
				"claude": "@anthropic-ai/claude-code",
				"codex":  "@openai/codex",
				"pi":     "@earendil-works/pi-coding-agent",
				"gemini": "@google/gemini-cli",
				"custom": "@example/custom",
			}[id]
			c.engineReleaseClient = &http.Client{Transport: engineReleaseRoundTripper(func(request *http.Request) (*http.Response, error) {
				calls++
				assert.Equal(t, "application/json", request.Header.Get("Accept"), "npm abbreviated install metadata omits publication timestamps")
				version := getVersionForSetup(data, c.engineRegistry)
				if id == "custom" {
					version = "1.2.3"
				}
				versionsSeen <- version
				var body []byte
				if id == "copilot" {
					packagesSeen <- ""
					body, _ = json.Marshal(map[string]any{"tag_name": "v" + version, "published_at": "2020-01-01T00:00:00Z"})
				} else {
					packageName := strings.TrimPrefix(request.URL.Path, "/")
					packagesSeen <- packageName
					body, _ = json.Marshal(map[string]any{"name": packageName, "time": map[string]string{version: "2020-01-01T00:00:00.123Z"}})
				}
				return engineReleaseResponse(string(body), 200), nil
			})}
			require.NoError(t, c.standaloneSteps().validateEngineReleaseCooldowns(c.engineBinding, data, "workflow.md"))
			require.Equal(t, 1, calls)
			require.Len(t, versionsSeen, 1)
			require.Len(t, packagesSeen, 1)
			assert.True(t, literalEngineReleaseVersion(<-versionsSeen), "defaults are literal and checked")
			assert.Equal(t, expectedPackage, <-packagesSeen)
			assert.Zero(t, c.BatchReport().WarningCount)
		})
	}
	for _, body := range []string{
		`{"name":"wrong","time":{"1.2.3":"2020-01-01T00:00:00Z"}}`,
		`{"name":"@openai/codex","time":{}}`,
		`{"name":"@openai/codex","time":{"1.2.3":"bad"}}`,
	} {
		c := NewCompiler()
		c.engineReleaseClient = &http.Client{Transport: engineReleaseRoundTripper(func(*http.Request) (*http.Response, error) {
			return engineReleaseResponse(body, 200), nil
		})}
		output := captureStderrOutput(t, func() {
			require.NoError(t, c.standaloneSteps().validateEngineReleaseCooldowns(c.engineBinding, &WorkflowData{Engine: &EngineConfig{ID: "codex", Version: "1.2.3"}}, "workflow.md"))
		})
		assert.Contains(t, output, "validate the release age manually")
	}
}

func TestEngineReleaseCooldownPiMetadataNegotiation(t *testing.T) {
	for _, young := range []bool{false, true} {
		t.Run(fmt.Sprintf("young=%t", young), func(t *testing.T) {
			c := NewCompiler()
			c.engineReleaseNow = func() time.Time {
				return time.Date(2026, 12, 8, 0, 0, 0, 0, time.UTC)
			}
			c.engineReleaseClient = &http.Client{Transport: engineReleaseRoundTripper(func(request *http.Request) (*http.Response, error) {
				assert.Equal(t, "https://registry.npmjs.org/@earendil-works%2Fpi-coding-agent", request.URL.String())
				assert.Empty(t, request.Header.Get("Authorization"))
				if request.Header.Get("Accept") != "application/json" {
					return engineReleaseResponse(`{"name":"@earendil-works/pi-coding-agent","versions":{}}`, 200), nil
				}
				published := "2020-01-01T00:00:00Z"
				if young {
					published = "2026-12-07T00:00:00Z"
				}
				body, err := json.Marshal(map[string]any{
					"name": "@earendil-works/pi-coding-agent",
					"time": map[string]string{string(constants.DefaultPiVersion): published},
				})
				require.NoError(t, err)
				return engineReleaseResponse(string(body), 200), nil
			})}
			err := c.standaloneSteps().validateEngineReleaseCooldowns(c.engineBinding, &WorkflowData{Engine: &EngineConfig{ID: "pi"}}, "workflow.md")
			if young {
				require.ErrorContains(t, err, "younger than the required 3-day cooldown")
			} else {
				require.NoError(t, err)
			}
			assert.Zero(t, c.BatchReport().WarningCount, "default Pi versions must be verified, not treated as missing metadata")
		})
	}
}

func TestEngineReleaseCooldownNPMStreamingMetadata(t *testing.T) {
	body := `{"name":"@openai/codex","time":{"1.2.3":"2020-01-01T00:00:00Z"},"readme":"` +
		strings.Repeat("x", 8*1024*1024+1) + `"}`
	published, err := parseNPMReleaseTime(strings.NewReader(body), "@openai/codex", "1.2.3")
	require.NoError(t, err)
	assert.Equal(t, time.Date(2020, 1, 1, 0, 0, 0, 0, time.UTC), published)
}

func TestEngineReleaseCooldownNPMRejectsDeepNesting(t *testing.T) {
	depth := maxNPMMetadataDepth + 2
	nested := strings.Repeat("[", depth) + strings.Repeat("]", depth)
	body := `{"name":"@openai/codex","dist-tags":` + nested + `,"time":{"1.2.3":"2020-01-01T00:00:00Z"}}`
	_, err := parseNPMReleaseTime(strings.NewReader(body), "@openai/codex", "1.2.3")
	require.ErrorContains(t, err, "nested too deeply")

	shallow := strings.Repeat("[", 8) + strings.Repeat("]", 8)
	body = `{"name":"@openai/codex","dist-tags":` + shallow + `,"time":{"1.2.3":"2020-01-01T00:00:00Z"}}`
	published, err := parseNPMReleaseTime(strings.NewReader(body), "@openai/codex", "1.2.3")
	require.NoError(t, err)
	assert.Equal(t, time.Date(2020, 1, 1, 0, 0, 0, 0, time.UTC), published)
}

func TestEngineReleaseCooldownDetection(t *testing.T) {
	c := newCooldownTestCompiler()
	days := 7
	data := &WorkflowData{Engine: &EngineConfig{ID: "pi", Cooldown: &days},
		SafeOutputs: &SafeOutputsConfig{ThreatDetection: &ThreatDetectionConfig{}}}
	c.engineReleaseNow = func() time.Time { return time.Date(2026, 1, 10, 0, 0, 0, 0, time.UTC) }
	c.engineReleaseClient = &http.Client{Transport: engineReleaseRoundTripper(func(request *http.Request) (*http.Response, error) {
		if request.URL.Host == "api.github.com" {
			body, _ := json.Marshal(map[string]any{"tag_name": "v" + string(constants.DefaultCopilotVersion), "published_at": "2026-01-08T00:00:00Z"})
			return engineReleaseResponse(string(body), 200), nil
		}
		body, _ := json.Marshal(map[string]any{"name": "@earendil-works/pi-coding-agent", "time": map[string]string{string(constants.DefaultPiVersion): "2020-01-01T00:00:00Z"}})
		return engineReleaseResponse(string(body), 200), nil
	})}
	// Same-engine detection uses the already-old Pi release.
	require.NoError(t, c.standaloneSteps().validateEngineReleaseCooldowns(c.engineBinding, data, "workflow.md"))
	// Explicit replacement must still enforce its own release age.
	data.SafeOutputs.ThreatDetection.EngineConfig = &EngineConfig{ID: "copilot", Cooldown: &days}
	require.ErrorContains(t, c.standaloneSteps().validateEngineReleaseCooldowns(c.engineBinding, data, "workflow.md"), "safe-outputs.threat-detection")
	zero := 0
	data.SafeOutputs.ThreatDetection.EngineConfig = &EngineConfig{ID: "copilot", Cooldown: &zero}
	require.NoError(t, c.standaloneSteps().validateEngineReleaseCooldowns(c.engineBinding, data, "workflow.md"))
	data.SafeOutputs.ThreatDetection.EngineConfig = &EngineConfig{ID: "copilot", Version: "${{ inputs.version }}"}
	require.NoError(t, c.standaloneSteps().validateEngineReleaseCooldowns(c.engineBinding, data, "workflow.md"))
}

func TestEngineReleaseCooldownWarningCoversAllApplicableSettings(t *testing.T) {
	c := NewCompiler()
	requests := 0
	c.engineReleaseClient = &http.Client{Transport: engineReleaseRoundTripper(func(*http.Request) (*http.Response, error) {
		requests++
		return engineReleaseResponse("", http.StatusServiceUnavailable), nil
	})}
	three, thirty := 3, 30
	data := &WorkflowData{
		Engine: &EngineConfig{ID: "copilot", Cooldown: &three},
		SafeOutputs: &SafeOutputsConfig{ThreatDetection: &ThreatDetectionConfig{
			EngineConfig: &EngineConfig{ID: "copilot", Cooldown: &thirty},
		}},
	}
	output := captureStderrOutput(t, func() {
		require.NoError(t, c.standaloneSteps().validateEngineReleaseCooldowns(c.engineBinding, data, "workflow.md"))
	})
	assert.Equal(t, 1, requests)
	assert.Equal(t, 1, c.BatchReport().WarningCount)
	assert.Contains(t, output, "every applicable engine.cooldown setting")
	assert.NotContains(t, output, "minimum 3 days")
}

func TestEngineReleaseCooldownDeprecatedFlagPreservesCopilotSDK(t *testing.T) {
	c := NewCompiler()
	var requestedURL string
	c.engineReleaseClient = &http.Client{Transport: engineReleaseRoundTripper(func(request *http.Request) (*http.Response, error) {
		requestedURL = request.URL.String()
		body, _ := json.Marshal(map[string]any{
			"tag_name":     "v" + string(constants.DefaultCopilotSDKNPMCLIVersion),
			"published_at": "2020-01-01T00:00:00Z",
		})
		return engineReleaseResponse(string(body), http.StatusOK), nil
	})}
	days := 7
	detectorConfig := &EngineConfig{ID: "copilot", CopilotSDK: true, Cooldown: &days}
	data := &WorkflowData{
		Engine:         &EngineConfig{ID: "pi", Command: "custom"},
		WorkflowPolicy: workflowpolicy.Resolved{Features: map[string]any{string(constants.GHAWDetectionFeatureFlag): false}},
		SafeOutputs:    &SafeOutputsConfig{ThreatDetection: &ThreatDetectionConfig{EngineConfig: detectorConfig}},
	}
	require.NoError(t, c.standaloneSteps().validateEngineReleaseCooldowns(c.engineBinding, data, "workflow.md"))
	assert.Contains(t, requestedURL, "/v"+string(constants.DefaultCopilotSDKNPMCLIVersion), "bundled SDK detection validates its paired CLI release")
	assert.True(t, detectorConfig.CopilotSDK, "validation must not mutate the configured detector")
}

func TestEngineReleaseCooldownNetworkSafety(t *testing.T) {
	t.Setenv("GH_HOST", "enterprise.example")
	t.Setenv("GH_TOKEN", "must-not-send")
	t.Setenv("NPM_CONFIG_REGISTRY", "https://enterprise.example/npm")
	c := NewCompiler()
	calls := 0
	c.engineReleaseClient = &http.Client{Transport: engineReleaseRoundTripper(func(request *http.Request) (*http.Response, error) {
		calls++
		assert.Equal(t, "api.github.com", request.URL.Host)
		assert.Empty(t, request.Header.Get("Authorization"))
		response := engineReleaseResponse("", 302)
		response.Header.Set("Location", "https://enterprise.example/private")
		return response, nil
	})}
	output := captureStderrOutput(t, func() {
		require.NoError(t, c.standaloneSteps().validateEngineReleaseCooldowns(c.engineBinding, &WorkflowData{Engine: &EngineConfig{ID: "copilot", Version: "1.2.3"}}, "workflow.md"))
	})
	assert.Equal(t, 1, calls, "redirects must not reach arbitrary hosts")
	assert.Contains(t, output, "validate the release age manually")
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	c = NewCompiler()
	c.ctx = ctx
	c.engineReleaseClient = &http.Client{Transport: engineReleaseRoundTripper(func(request *http.Request) (*http.Response, error) {
		return nil, request.Context().Err()
	})}
	require.ErrorIs(t, c.standaloneSteps().validateEngineReleaseCooldowns(c.engineBinding, &WorkflowData{Engine: &EngineConfig{ID: "copilot", Version: "1.2.3"}}, "workflow.md"), context.Canceled)
}

func TestCopilotCooldownCompileTimeOnly(t *testing.T) {
	for _, test := range []struct {
		version string
		days    string
	}{{"v1.2.3", "0"}, {"1.2.3", "0"}, {"latest", "7"}, {"${{ inputs.version }}", "7"}} {
		t.Run(test.version, func(t *testing.T) {
			steps := stepsToString(generateCopilotInstallerSteps(test.version, "Install Copilot", false, "", "", "", testEngineChecksumsPin, 7))
			assert.Contains(t, steps, "--cooldown-days "+test.days)
			assert.Contains(t, steps, "--checksums-sha256 "+testEngineChecksumsPin)
		})
	}
}

func TestEngineReleaseCooldownResolvedTargets(t *testing.T) {
	c := NewCompiler()
	for _, id := range []string{"copilot-experimental", "codex-experimental"} {
		data := &WorkflowData{Engine: &EngineConfig{ID: id}}
		target, supported := c.engineReleaseTarget(data.Engine, data.SelectedEngine())
		require.True(t, supported)
		engine, err := c.engineRegistry.GetEngineByPrefix(id)
		require.NoError(t, err)
		assert.Equal(t, getInstallationVersion(data, engine, c.engineRegistry), target.version)
	}
	def := &EngineDefinition{ID: "crush", Version: "0.98.1", Behaviors: &EngineBehaviorDefinition{
		Installation: &EngineInstallationDefinition{PackageManager: "npm", PackageName: "@charmland/crush"},
	}}
	engine, err := NewBehaviorDefinedEngine(def)
	require.NoError(t, err)
	require.NoError(t, c.engineRegistry.Register(engine))
	target, supported := c.engineReleaseTarget(&EngineConfig{ID: "crush", Version: def.Version}, def)
	require.True(t, supported, "built-in behavior top-level version must not be overwritten by an empty installation.version")
	assert.Equal(t, "0.98.1", target.version)
	assert.Equal(t, "@charmland/crush", target.packageName)

	prefixDef := &EngineDefinition{ID: "prefix-engine", Behaviors: &EngineBehaviorDefinition{Installation: &EngineInstallationDefinition{
		PackageManager: "npm", PackageName: "@example/prefix-engine", Version: "1.2.3",
	}}}
	prefixEngine, err := NewBehaviorDefinedEngine(prefixDef)
	require.NoError(t, err)
	require.NoError(t, c.engineRegistry.Register(prefixEngine))
	target, supported = c.engineReleaseTarget(&EngineConfig{ID: "prefix-engine-experimental"}, nil)
	require.True(t, supported)
	assert.Equal(t, "1.2.3", target.version)
	assert.Equal(t, "@example/prefix-engine", target.packageName)

	alias := &EngineDefinition{ID: "copilot-catalog-alias", RuntimeID: "copilot"}
	c.engineCatalog.Register(alias)
	target, supported = c.engineReleaseTarget(&EngineConfig{ID: alias.ID}, nil)
	require.True(t, supported)
	assert.Equal(t, string(constants.DefaultCopilotVersion), target.version)
	assert.Empty(t, target.packageName)
}

func TestEngineReleaseCooldownExternalCommand(t *testing.T) {
	t.Run("custom Pi command still installs the detector CLI", func(t *testing.T) {
		c := newCooldownTestCompiler()
		c.engineReleaseNow = func() time.Time { return time.Date(2020, 1, 2, 0, 0, 0, 0, time.UTC) }
		data := &WorkflowData{
			Engine:      &EngineConfig{ID: "pi", Command: "custom-pi"},
			SafeOutputs: &SafeOutputsConfig{ThreatDetection: &ThreatDetectionConfig{}},
		}
		require.ErrorContains(t, c.standaloneSteps().validateEngineReleaseCooldowns(c.engineBinding, data, "workflow.md"), "safe-outputs.threat-detection")
		assert.Equal(t, "custom-pi", data.Engine.Command)
	})

	for _, external := range []bool{false, true} {
		t.Run(strconv.FormatBool(external), func(t *testing.T) {
			c := newCooldownTestCompiler()
			c.engineReleaseNow = func() time.Time { return time.Date(2026, 1, 10, 0, 0, 0, 0, time.UTC) }
			calls := 0
			c.engineReleaseClient = &http.Client{Transport: engineReleaseRoundTripper(func(request *http.Request) (*http.Response, error) {
				calls++
				body, _ := json.Marshal(map[string]any{"tag_name": "v" + string(constants.DefaultCopilotVersion), "published_at": "2026-01-09T00:00:00Z"})
				return engineReleaseResponse(string(body), 200), nil
			})}
			data := &WorkflowData{
				Engine:         &EngineConfig{ID: "copilot", Command: "custom"},
				WorkflowPolicy: workflowpolicy.Resolved{Features: map[string]any{string(constants.GHAWDetectionFeatureFlag): external}},
				SafeOutputs:    &SafeOutputsConfig{ThreatDetection: &ThreatDetectionConfig{}},
			}
			err := c.standaloneSteps().validateEngineReleaseCooldowns(c.engineBinding, data, "workflow.md")
			require.ErrorContains(t, err, "safe-outputs.threat-detection")
			assert.Equal(t, 1, calls, "bundled detection installs the standard CLI despite main command")
			assert.Equal(t, "custom", data.Engine.Command, "validation must not mutate the main config")
		})
	}
}

func TestCompileEngineReleaseCooldownLiteral(t *testing.T) {
	for _, id := range []string{"copilot", "codex"} {
		t.Run(id, func(t *testing.T) {
			c := newCooldownTestCompiler()
			c.engineReleaseNow = func() time.Time { return time.Date(2026, 1, 10, 0, 0, 0, 0, time.UTC) }
			c.engineReleaseClient = &http.Client{Transport: engineReleaseRoundTripper(func(request *http.Request) (*http.Response, error) {
				body := `{"tag_name":"v1.2.3","published_at":"2026-01-09T00:00:00Z"}`
				if id == "codex" {
					body = `{"name":"@openai/codex","time":{"1.2.3":"2026-01-09T00:00:00Z"}}`
				}
				return engineReleaseResponse(body, 200), nil
			})}
			pin := ""
			if id == "copilot" {
				pin = "  checksums-sha256: " + testEngineChecksumsPin + "\n"
			}
			path := filepath.Join(t.TempDir(), "literal.md")
			content := fmt.Sprintf("---\non: workflow_dispatch\nnetwork: defaults\nengine:\n  id: %s\n  version: 1.2.3\n%s---\nInspect the repository.\n", id, pin)
			require.NoError(t, os.WriteFile(path, []byte(content), 0o644))
			require.ErrorContains(t, c.CompileWorkflow(path), "3-day cooldown", "schema skipping does not bypass cooldown validation")
			_, err := os.Stat(strings.TrimSuffix(path, ".md") + ".lock.yml")
			assert.True(t, os.IsNotExist(err), "young releases must not emit a lock")

			// The same young release is allowed when the workflow explicitly
			// opts out, with strict mode still enabled.
			require.Contains(t, content, "network: defaults\n")
			content = strings.Replace(content, "network: defaults\n", "strict: true\nnetwork: defaults\n", 1)
			require.Contains(t, content, "  version: 1.2.3\n")
			content = strings.Replace(content, "  version: 1.2.3\n", "  version: 1.2.3\n  cooldown: 0\n", 1)
			require.NoError(t, os.WriteFile(path, []byte(content), 0o644))
			require.NoError(t, c.CompileWorkflow(path))
			require.FileExists(t, strings.TrimSuffix(path, ".md")+".lock.yml")
		})
	}
}

func TestEngineReleaseCooldownChecksumWithoutVersion(t *testing.T) {
	c := NewCompiler()
	data := &WorkflowData{Engine: &EngineConfig{ID: "copilot", ChecksumsSHA256: testEngineChecksumsPin}}
	require.ErrorContains(t, c.validateReleaseIntegrityPins(data), "explicit semantic release version")
}
