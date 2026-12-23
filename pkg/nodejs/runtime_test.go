package nodejs_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/github/gh-aw/pkg/nodejs"
	"github.com/github/gh-aw/pkg/nodejs/nodejstest"
)

func requireNode(t *testing.T) {
	t.Helper()
	if _, err := nodejs.Executable(); err != nil {
		t.Skipf("node unavailable: %v", err)
	}
}

func newTestRuntime(t *testing.T, opts nodejs.Options) *nodejs.Runtime {
	t.Helper()
	rt := nodejs.New(opts)
	t.Cleanup(func() {
		_ = rt.Close()
	})
	return rt
}

var (
	testLib = nodejs.Dir(filepath.Join("testdata", "nodejs"))
	greetFn = nodejs.Bind[greetRequest, greetReply](testLib.Module("greet.cjs"), "greet")
	greetAt = nodejs.Bind[greetRequest, greetReply](testLib.Module("greet.cjs"), "greetAt")

	pidFn         = nodejs.Bind[struct{}, pidReply](testLib.Module("fixtures.cjs"), "pid")
	echoFn        = nodejs.Bind[echoRequest, echoReply](testLib.Module("fixtures.cjs"), "echo")
	sleepFn       = nodejs.Bind[sleepRequest, sleepReply](testLib.Module("fixtures.cjs"), "sleep")
	counterFn     = nodejs.Bind[struct{}, counterReply](testLib.Module("fixtures.cjs"), "counter")
	busyFn        = nodejs.Bind[struct{}, struct{}](testLib.Module("fixtures.cjs"), "busy")
	envKeysFn     = nodejs.Bind[struct{}, envKeysReply](testLib.Module("fixtures.cjs"), "envKeys")
	envGetFn      = nodejs.Bind[envGetRequest, envGetReply](testLib.Module("fixtures.cjs"), "envGet")
	killHostFn    = nodejs.Bind[struct{}, struct{}](testLib.Module("fixtures.cjs"), "killHost")
	extraFieldFn  = nodejs.Bind[struct{}, greetReply](testLib.Module("fixtures.cjs"), "extraField")
	missingExpFn  = nodejs.Bind[struct{}, struct{}](testLib.Module("fixtures.cjs"), "doesNotExist")
	throwCodedFn  = nodejs.Bind[struct{}, struct{}](testLib.Module("fixtures.cjs"), "throwCoded")
	callHandlerFn = nodejs.Bind[handlerCallRequest, handlerCallReply](testLib.Module("fixtures.cjs"), "callHandler")
	callBadArgFn  = nodejs.Bind[badArgRequest, handlerCallReply](testLib.Module("fixtures.cjs"), "callHandlerUnserializable")
	parallelHndFn = nodejs.Bind[struct{}, parallelHandlersReply](testLib.Module("fixtures.cjs"), "callHandlersParallel")
	emitOutputFn  = nodejs.Bind[struct{}, okReply](testLib.Module("fixtures.cjs"), "emitOutput")
	exitCodeFn    = nodejs.Bind[exitCodeRequest, struct{}](testLib.Module("fixtures.cjs"), "exitCode")
)

type greetRequest struct {
	Name string `json:"name"`
}

type greetReply struct {
	Text string `json:"text"`
}

type pidReply struct {
	PID int    `json:"pid"`
	CWD string `json:"cwd"`
}

type echoRequest struct {
	Payload any `json:"payload"`
}

type echoReply struct {
	Payload any `json:"payload"`
}

type sleepRequest struct {
	MS int `json:"ms"`
}

type sleepReply struct {
	Slept int `json:"slept"`
}

type counterReply struct {
	Count int `json:"count"`
}

type envKeysReply struct {
	Keys []string `json:"keys"`
}

type envGetRequest struct {
	Key string `json:"key"`
}

type envGetReply struct {
	Value          string `json:"value"`
	HasNodeOptions bool   `json:"has_node_options"`
}

type handlerCallRequest struct {
	Name string `json:"name"`
	Args any    `json:"args"`
}

type badArgRequest struct {
	Kind string `json:"kind"`
}

type handlerCallReply struct {
	Value any `json:"value"`
}

type parallelHandlersReply struct {
	First  string `json:"first"`
	Second string `json:"second"`
}

type okReply struct {
	OK bool `json:"ok"`
}

type exitCodeRequest struct {
	Code int `json:"code"`
}

func TestDefaultRuntimeIsOneProcess(t *testing.T) {
	requireNode(t)
	d1, d2 := nodejs.Default(), nodejs.Default()
	if d1 != d2 {
		t.Fatal("Default() did not return the same pointer")
	}

	first, err := nodejs.Call(t.Context(), nodejs.Default(), pidFn, struct{}{})
	if err != nil {
		t.Fatalf("first nodejs.Call(Default(), pid): %v", err)
	}
	second, err := nodejs.Call(t.Context(), nodejs.Default(), pidFn, struct{}{})
	if err != nil {
		t.Fatalf("second nodejs.Call(Default(), pid): %v", err)
	}
	if first.PID != second.PID {
		t.Fatalf("Default() used different pids: %d vs %d", first.PID, second.PID)
	}

	rt := newTestRuntime(t, nodejs.Options{})
	dedicated, err := nodejs.Call(t.Context(), rt, pidFn, struct{}{})
	if err != nil {
		t.Fatalf("rt.Call(pid): %v", err)
	}
	if dedicated.PID == first.PID {
		t.Fatalf("dedicated runtime shared pid %d with Default()", dedicated.PID)
	}
}

func TestCallGreetAndDeepPayload(t *testing.T) {
	requireNode(t)
	rt := newTestRuntime(t, nodejs.Options{})

	reply, err := nodejs.Call(t.Context(), rt, greetFn, greetRequest{Name: "Ada"})
	if err != nil {
		t.Fatalf("greet failed: %v", err)
	}
	if reply.Text != "Hello Ada" {
		t.Fatalf("got %q, want %q", reply.Text, "Hello Ada")
	}

	var nested any = "leaf"
	for range 64 {
		nested = map[string]any{"child": nested}
	}
	echoed, err := nodejs.Call(t.Context(), rt, echoFn, echoRequest{Payload: nested})
	if err != nil {
		t.Fatalf("echo depth-64 failed: %v", err)
	}
	cur := echoed.Payload
	for i := range 64 {
		m, ok := cur.(map[string]any)
		if !ok {
			t.Fatalf("depth %d: expected map, got %T", i, cur)
		}
		cur = m["child"]
	}
	if cur != "leaf" {
		t.Fatalf("got leaf %v, want %q", cur, "leaf")
	}
}

func TestDispatchReturnsBeforeTaskFinishes(t *testing.T) {
	requireNode(t)
	rt := newTestRuntime(t, nodejs.Options{Concurrency: 2})
	// Warm up the host process so timing measures only task execution.
	if _, err := nodejs.Call(t.Context(), rt, pidFn, struct{}{}); err != nil {
		t.Fatalf("warm-up failed: %v", err)
	}

	start := time.Now()
	first := nodejs.Dispatch(t.Context(), rt, sleepFn, sleepRequest{MS: 300})
	select {
	case <-first.Done():
		t.Fatal("Done() closed immediately after Dispatch")
	default:
	}
	second := nodejs.Dispatch(t.Context(), rt, sleepFn, sleepRequest{MS: 300})

	r1, err := first.Wait()
	if err != nil {
		t.Fatalf("first.Wait: %v", err)
	}
	r2, err := second.Wait()
	if err != nil {
		t.Fatalf("second.Wait: %v", err)
	}
	elapsed := time.Since(start)
	if r1.Slept != 300 || r2.Slept != 300 {
		t.Fatalf("unexpected sleep replies: %+v, %+v", r1, r2)
	}
	if elapsed >= 550*time.Millisecond {
		t.Fatalf("two 300ms parallel tasks took %v, expected < 550ms", elapsed)
	}

	again, err := first.Wait()
	if err != nil || again != r1 {
		t.Fatalf("second Wait returned (%+v, %v), want (%+v, nil)", again, err, r1)
	}
}

func TestTaskIsolationCounter(t *testing.T) {
	requireNode(t)
	rt := newTestRuntime(t, nodejs.Options{})
	for i := range 3 {
		reply, err := nodejs.Call(t.Context(), rt, counterFn, struct{}{})
		if err != nil {
			t.Fatalf("call %d: %v", i, err)
		}
		if reply.Count != 1 {
			t.Fatalf("call %d: got count %d, want 1", i, reply.Count)
		}
	}
}

func TestCancellationAndDeadline(t *testing.T) {
	requireNode(t)
	rt := newTestRuntime(t, nodejs.Options{})

	ctx, cancel := context.WithCancel(t.Context())
	task := nodejs.Dispatch(ctx, rt, sleepFn, sleepRequest{MS: 5000})
	time.Sleep(50 * time.Millisecond)
	cancel()
	_, err := task.Wait()
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("got %v, want context.Canceled", err)
	}

	busyCtx, busyCancel := context.WithTimeout(t.Context(), 100*time.Millisecond)
	defer busyCancel()
	start := time.Now()
	_, err = nodejs.Call(busyCtx, rt, busyFn, struct{}{})
	elapsed := time.Since(start)
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("busy loop got %v, want context.DeadlineExceeded", err)
	}
	if elapsed >= time.Second {
		t.Fatalf("busy loop cancellation took %v, expected < 1s", elapsed)
	}

	reply, err := nodejs.Call(t.Context(), rt, greetFn, greetRequest{Name: "Grace"})
	if err != nil || reply.Text != "Hello Grace" {
		t.Fatalf("follow-up task after busy loop failed: (%+v, %v)", reply, err)
	}
}

func TestConcurrencyAndNestedHandlerDispatch(t *testing.T) {
	requireNode(t)
	rt := newTestRuntime(t, nodejs.Options{Concurrency: 1})
	if _, err := nodejs.Call(t.Context(), rt, pidFn, struct{}{}); err != nil {
		t.Fatalf("warm-up: %v", err)
	}

	start := time.Now()
	t1 := nodejs.Dispatch(t.Context(), rt, sleepFn, sleepRequest{MS: 200})
	t2 := nodejs.Dispatch(t.Context(), rt, sleepFn, sleepRequest{MS: 200})
	if _, err := t1.Wait(); err != nil {
		t.Fatalf("t1: %v", err)
	}
	if _, err := t2.Wait(); err != nil {
		t.Fatalf("t2: %v", err)
	}
	if elapsed := time.Since(start); elapsed < 400*time.Millisecond {
		t.Fatalf("two 200ms tasks with Concurrency=1 took %v, expected >= 400ms", elapsed)
	}

	nestedFn := callHandlerFn.Handle("nested", func(ctx context.Context, _ json.RawMessage) (any, error) {
		reply, err := nodejs.Call(ctx, rt, greetFn, greetRequest{Name: "Nested"})
		if err != nil {
			return nil, err
		}
		return reply.Text, nil
	})
	reply, err := nodejs.Call(t.Context(), rt, nestedFn, handlerCallRequest{Name: "nested", Args: nil})
	if err != nil {
		t.Fatalf("nested dispatch failed: %v", err)
	}
	if reply.Value != "Hello Nested" {
		t.Fatalf("got %v, want %q", reply.Value, "Hello Nested")
	}
}

func TestEnvironmentInheritanceAndOverrides(t *testing.T) {
	requireNode(t)

	isolated := newTestRuntime(t, nodejs.Options{Env: []string{"ONLY=1"}})
	keysReply, err := nodejs.Call(t.Context(), isolated, envKeysFn, struct{}{})
	if err != nil {
		t.Fatalf("envKeys on isolated runtime: %v", err)
	}
	if !slices.Equal(keysReply.Keys, []string{"ONLY"}) {
		t.Fatalf("got env keys %v, want [ONLY]", keysReply.Keys)
	}

	overrideReply, err := nodejs.Call(t.Context(), isolated, envKeysFn.Env([]string{"X=1"}), struct{}{})
	if err != nil {
		t.Fatalf("envKeys with Func.Env: %v", err)
	}
	if !slices.Equal(overrideReply.Keys, []string{"X"}) {
		t.Fatalf("got env keys %v, want [X]", overrideReply.Keys)
	}

	inherited := newTestRuntime(t, nodejs.Options{})
	if _, err := nodejs.Call(t.Context(), inherited, pidFn, struct{}{}); err != nil {
		t.Fatalf("start inherited runtime: %v", err)
	}
	t.Setenv("GH_AW_NODEJS_DYNAMIC_ENV", "visible")
	t.Setenv("NODE_OPTIONS", "--no-warnings")

	got, err := nodejs.Call(t.Context(), inherited, envGetFn, envGetRequest{Key: "GH_AW_NODEJS_DYNAMIC_ENV"})
	if err != nil {
		t.Fatalf("envGet: %v", err)
	}
	if got.Value != "visible" {
		t.Fatalf("got %q, want %q", got.Value, "visible")
	}
	if got.HasNodeOptions {
		t.Fatal("NODE_OPTIONS leaked into task environment")
	}
}

func TestCloseAndRestart(t *testing.T) {
	requireNode(t)
	rt := newTestRuntime(t, nodejs.Options{})

	before, err := nodejs.Call(t.Context(), rt, pidFn, struct{}{})
	if err != nil {
		t.Fatalf("initial pid: %v", err)
	}

	sleeping := nodejs.Dispatch(t.Context(), rt, sleepFn, sleepRequest{MS: 5000})
	time.Sleep(50 * time.Millisecond)

	if err := rt.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	_, err = sleeping.Wait()
	if !errors.Is(err, nodejs.ErrClosed) {
		t.Fatalf("sleeping task got %v, want ErrClosed", err)
	}

	if _, err := os.Stat(before.CWD); !os.IsNotExist(err) {
		t.Fatalf("staging directory %q still exists after Close: %v", before.CWD, err)
	}

	after, err := nodejs.Call(t.Context(), rt, pidFn, struct{}{})
	if err != nil {
		t.Fatalf("restart pid: %v", err)
	}
	if after.PID == before.PID {
		t.Fatalf("restarted process reused pid %d", after.PID)
	}
}

func TestHostCrashRecovery(t *testing.T) {
	requireNode(t)
	if runtime.GOOS == "windows" {
		t.Skip("SIGKILL test is Unix-specific")
	}
	rt := newTestRuntime(t, nodejs.Options{})

	_, err := nodejs.Call(t.Context(), rt, killHostFn, struct{}{})
	if err == nil || !strings.Contains(err.Error(), "runtime exited during call") {
		t.Fatalf("got %v, want error containing 'runtime exited during call'", err)
	}

	reply, err := nodejs.Call(t.Context(), rt, greetFn, greetRequest{Name: "Recovered"})
	if err != nil || reply.Text != "Hello Recovered" {
		t.Fatalf("recovery call failed: (%+v, %v)", reply, err)
	}
}

func TestMissingAndMalformedExecutable(t *testing.T) {
	missing := newTestRuntime(t, nodejs.Options{Executable: "gh-aw-missing-node"})
	_, err := nodejs.Call(t.Context(), missing, pidFn, struct{}{})
	if !errors.Is(err, nodejs.ErrUnavailable) {
		t.Fatalf("missing executable got %v, want ErrUnavailable", err)
	}

	if runtime.GOOS == "windows" {
		t.Skip("POSIX shell stub test is Unix-specific")
	}
	stubDir := t.TempDir()
	stubPath := filepath.Join(stubDir, "fake-node")
	if err := os.WriteFile(stubPath, []byte("#!/bin/sh\necho not-json\n"), 0o755); err != nil {
		t.Fatalf("write stub: %v", err)
	}
	malformed := newTestRuntime(t, nodejs.Options{Executable: stubPath})
	_, err = nodejs.Call(t.Context(), malformed, pidFn, struct{}{})
	if err == nil || !strings.Contains(err.Error(), "runtime failed to start") {
		t.Fatalf("malformed executable got %v, want 'runtime failed to start'", err)
	}
	if errors.Is(err, nodejs.ErrUnavailable) {
		t.Fatalf("malformed executable must not wrap ErrUnavailable: %v", err)
	}
}

func TestRelativeExecutablePath(t *testing.T) {
	nodePath, err := nodejs.Executable()
	if err != nil {
		t.Skipf("node unavailable: %v", err)
	}
	dir, err := os.MkdirTemp(".", "nodejs-test-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	link := filepath.Join(dir, "node")
	if err := os.Symlink(nodePath, link); err != nil {
		if runtime.GOOS == "windows" || runtime.GOOS == "plan9" {
			t.Skipf("cannot create node symlink: %v", err)
		}
		t.Fatal(err)
	}

	rt := newTestRuntime(t, nodejs.Options{Executable: "." + string(filepath.Separator) + link})
	if _, err := nodejs.Call(t.Context(), rt, pidFn, struct{}{}); err != nil {
		t.Fatalf("call with relative executable: %v", err)
	}
}

func TestHostPreservesExecutableSymlinkName(t *testing.T) {
	if runtime.GOOS == "windows" || runtime.GOOS == "plan9" {
		t.Skip("test executable uses a POSIX shell and symlinks")
	}
	nodePath, err := nodejs.Executable()
	if err != nil {
		t.Skipf("node unavailable: %v", err)
	}
	dir := t.TempDir()
	target := filepath.Join(dir, "shim")
	script := "#!/bin/sh\n[ \"${0##*/}\" = node ] || exit 1\nexec \"$NODE_TEST_EXEC\" \"$@\"\n"
	if err := os.WriteFile(target, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(dir, "node")
	if err := os.Symlink(target, link); err != nil {
		t.Fatal(err)
	}
	t.Setenv("NODE_TEST_EXEC", nodePath)
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	for _, executable := range []string{"", link} {
		t.Run("executable="+executable, func(t *testing.T) {
			rt := newTestRuntime(t, nodejs.Options{Executable: executable})
			if _, err := nodejs.Call(t.Context(), rt, pidFn, struct{}{}); err != nil {
				t.Fatalf("call through node symlink: %v", err)
			}
		})
	}
}

func TestRelativeTempDir(t *testing.T) {
	if runtime.GOOS == "windows" || runtime.GOOS == "plan9" {
		t.Skip("TMPDIR is not used for temporary files on this platform")
	}
	requireNode(t)
	relativeTemp, err := os.MkdirTemp(".", "nodejs-test-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(relativeTemp) })
	tempDir, err := filepath.Abs(relativeTemp)
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("TMPDIR", relativeTemp)

	rt := newTestRuntime(t, nodejs.Options{})
	reply, err := nodejs.Call(t.Context(), rt, pidFn, struct{}{})
	if err != nil {
		t.Fatalf("call with relative TMPDIR: %v", err)
	}
	tempDir, err = filepath.EvalSymlinks(tempDir)
	if err != nil {
		t.Fatal(err)
	}
	staging, err := filepath.EvalSymlinks(reply.CWD)
	if err != nil {
		t.Fatal(err)
	}
	if filepath.Dir(staging) != tempDir {
		t.Fatalf("staging directory %q is not directly under %q", staging, tempDir)
	}
}

func TestHostRejectsTempPathWithControlCharacters(t *testing.T) {
	if runtime.GOOS == "windows" || runtime.GOOS == "plan9" {
		t.Skip("TMPDIR is not used for temporary files on this platform")
	}
	requireNode(t)
	tempDir := filepath.Join(t.TempDir(), "invalid\npath")
	if err := os.Mkdir(tempDir, 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("TMPDIR", tempDir)
	rt := newTestRuntime(t, nodejs.Options{})
	if _, err := nodejs.Call(t.Context(), rt, pidFn, struct{}{}); err == nil {
		t.Fatal("expected a temporary path with control characters to be rejected")
	}
	entries, err := os.ReadDir(tempDir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 0 {
		t.Fatalf("unexpected staging files: %v", entries)
	}
}

func TestHostLaunchKeepsTempPathInArguments(t *testing.T) {
	if runtime.GOOS == "windows" || runtime.GOOS == "plan9" {
		t.Skip("test executable uses a POSIX shell")
	}
	nodePath, err := nodejs.Executable()
	if err != nil {
		t.Skipf("node unavailable: %v", err)
	}
	root := t.TempDir()
	tempDir := filepath.Join(root, "--temp;touch unexpected")
	if err := os.Mkdir(tempDir, 0o700); err != nil {
		t.Fatal(err)
	}
	argsFile := filepath.Join(root, "args")
	wrapper := filepath.Join(root, "node wrapper")
	script := "#!/bin/sh\nprintf '%s\\n' \"$@\" > \"$NODE_TEST_ARGS\"\nexec \"$NODE_TEST_EXEC\" \"$@\"\n"
	if err := os.WriteFile(wrapper, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("TMPDIR", tempDir)
	t.Setenv("NODE_TEST_ARGS", argsFile)
	t.Setenv("NODE_TEST_EXEC", nodePath)

	rt := newTestRuntime(t, nodejs.Options{Executable: wrapper})
	reply, err := nodejs.Call(t.Context(), rt, pidFn, struct{}{})
	if err != nil {
		t.Fatalf("call with metacharacters in temp path: %v", err)
	}
	args, err := os.ReadFile(argsFile)
	if err != nil {
		t.Fatal(err)
	}
	want := filepath.Join(reply.CWD, "host.cjs") + "\n" + reply.CWD + "\n"
	if string(args) != want {
		t.Fatalf("host arguments = %q, want %q", args, want)
	}
	if _, err := os.Stat(filepath.Join(reply.CWD, "unexpected")); !os.IsNotExist(err) {
		t.Fatalf("unexpected shell side effect: %v", err)
	}
}

func TestSymlinkSensitiveLaunchPaths(t *testing.T) {
	if runtime.GOOS == "windows" || runtime.GOOS == "plan9" {
		t.Skip("symlink-sensitive TMPDIR test requires Unix")
	}
	nodePath, err := nodejs.Executable()
	if err != nil {
		t.Skipf("node unavailable: %v", err)
	}
	root := t.TempDir()
	target := filepath.Join(root, "target")
	if err := os.MkdirAll(filepath.Join(target, "bin"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(target, "tmp"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(target, "bin"), filepath.Join(root, "link")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(nodePath, filepath.Join(target, "node")); err != nil {
		t.Fatal(err)
	}
	prefix := filepath.Join(root, "link") + string(filepath.Separator) + ".." + string(filepath.Separator)
	tempDir, err := filepath.EvalSymlinks(filepath.Join(target, "tmp"))
	if err != nil {
		t.Fatal(err)
	}
	for _, tt := range []struct {
		name       string
		executable string
		temp       string
	}{
		{"executable", prefix + "node", tempDir},
		{"temp", nodePath, prefix + "tmp"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Setenv("TMPDIR", tt.temp)
			rt := newTestRuntime(t, nodejs.Options{Executable: tt.executable})
			reply, err := nodejs.Call(t.Context(), rt, pidFn, struct{}{})
			if err != nil {
				t.Fatalf("call with symlink-sensitive path: %v", err)
			}
			staging, err := filepath.EvalSymlinks(reply.CWD)
			if err != nil {
				t.Fatal(err)
			}
			if filepath.Dir(staging) != tempDir {
				t.Fatalf("staging directory %q is not directly under %q", staging, tempDir)
			}
		})
	}
}

func TestCloseUnblocksWhenHostStopsReadingStdin(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX shell stub test is Unix-specific")
	}
	stubDir := t.TempDir()
	stubPath := filepath.Join(stubDir, "stalled-host")
	stubScript := "#!/bin/sh\nprintf '{\"ready\":\"v24.0.0\"}\\n'\nexec sleep 60\n"
	if err := os.WriteFile(stubPath, []byte(stubScript), 0o755); err != nil {
		t.Fatalf("write stub: %v", err)
	}

	rt := newTestRuntime(t, nodejs.Options{Executable: stubPath})
	// Fill the stdin pipe buffer so writeFrame blocks while holding writeMu.
	bigPayload := strings.Repeat("x", 1024*1024)
	task := nodejs.Dispatch(t.Context(), rt, echoFn, echoRequest{Payload: bigPayload})
	time.Sleep(150 * time.Millisecond)

	start := time.Now()
	if err := rt.Close(); err != nil {
		t.Fatalf("Close failed: %v", err)
	}
	if elapsed := time.Since(start); elapsed > 5*time.Second {
		t.Fatalf("Close took %v on stalled host, expected <= 5s", elapsed)
	}
	if _, err := task.Wait(); err == nil {
		t.Fatal("expected blocked task to fail after Close")
	}
}

func TestShapesExportsAndErrors(t *testing.T) {
	requireNode(t)
	rt := newTestRuntime(t, nodejs.Options{})

	// Emit an unknown JSON field while keeping a closed struct request shape.
	unknownReqFn := nodejs.Bind[unknownFieldRequest, greetReply](testLib.Module("greet.cjs"), "greet")
	_, err := nodejs.Call(t.Context(), rt, unknownReqFn, unknownFieldRequest{Name: "Ada"})
	var jsErr *nodejs.Error
	if !errors.As(err, &jsErr) || jsErr.Code != "request_invalid" {
		t.Fatalf("unknown request field got %v, want *nodejs.Error{Code: request_invalid}", err)
	}

	_, err = nodejs.Call(t.Context(), rt, extraFieldFn, struct{}{})
	jsErr = nil
	if !errors.As(err, &jsErr) || jsErr.Code != "response_invalid" {
		t.Fatalf("extra response field got %v, want *nodejs.Error{Code: response_invalid}", err)
	}

	_, err = nodejs.Call(t.Context(), rt, missingExpFn, struct{}{})
	jsErr = nil
	if !errors.As(err, &jsErr) || jsErr.Code != "export_missing" {
		t.Fatalf("missing export got %v, want *nodejs.Error{Code: export_missing}", err)
	}

	_, err = nodejs.Call(t.Context(), rt, throwCodedFn, struct{}{})
	jsErr = nil
	if !errors.As(err, &jsErr) || jsErr.Name != "CustomError" || jsErr.Code != "E_CUSTOM" {
		t.Fatalf("coded error got %v, want Name=CustomError Code=E_CUSTOM", err)
	}
}

type unknownFieldRequest struct {
	Name string `json:"name"`
}

func (u unknownFieldRequest) MarshalJSON() ([]byte, error) {
	return json.Marshal(map[string]any{
		"name":  u.Name,
		"extra": true,
	})
}

func TestHandlersOutputExitAndEmbeddedLibrary(t *testing.T) {
	requireNode(t)
	rt := newTestRuntime(t, nodejs.Options{})

	// Handler success
	fn := greetAt.Handle("now", func(_ context.Context, _ json.RawMessage) (any, error) {
		return "2026-01-01T00:00:00Z", nil
	})
	reply, err := nodejs.Call(t.Context(), rt, fn, greetRequest{Name: "Ada"})
	if err != nil {
		t.Fatalf("greetAt failed: %v", err)
	}
	if reply.Text != "Hello Ada, it is 2026-01-01T00:00:00Z" {
		t.Fatalf("got %q", reply.Text)
	}

	// Handler error rejects JS promise
	errFn := callHandlerFn.Handle("fail", func(_ context.Context, _ json.RawMessage) (any, error) {
		return nil, errors.New("go-side failure")
	})
	_, err = nodejs.Call(t.Context(), rt, errFn, handlerCallRequest{Name: "fail"})
	var jsErr *nodejs.Error
	if !errors.As(err, &jsErr) || !strings.Contains(jsErr.Message, "go-side failure") {
		t.Fatalf("handler error got %v, want *nodejs.Error containing 'go-side failure'", err)
	}

	// Unregistered handler rejects
	_, err = nodejs.Call(t.Context(), rt, callHandlerFn, handlerCallRequest{Name: "unregistered"})
	jsErr = nil
	if !errors.As(err, &jsErr) || !strings.Contains(jsErr.Message, "unknown Go handler: unregistered") {
		t.Fatalf("unregistered handler got %v", err)
	}

	// Handler returning (nil, nil) resolves cleanly to null
	nilFn := callHandlerFn.Handle("nilres", func(_ context.Context, _ json.RawMessage) (any, error) {
		return nil, nil
	})
	nilReply, err := nodejs.Call(t.Context(), rt, nilFn, handlerCallRequest{Name: "nilres"})
	if err != nil || nilReply.Value != nil {
		t.Fatalf("nil handler result got (%+v, %v), want (<nil>, nil)", nilReply, err)
	}

	// Handler returning an unmarshalable value rejects instead of hanging
	badMarshalFn := callHandlerFn.Handle("badmarshal", func(_ context.Context, _ json.RawMessage) (any, error) {
		return func() {}, nil
	})
	_, err = nodejs.Call(t.Context(), rt, badMarshalFn, handlerCallRequest{Name: "badmarshal"})
	jsErr = nil
	if !errors.As(err, &jsErr) || !strings.Contains(jsErr.Message, "encode handler badmarshal result") {
		t.Fatalf("unmarshalable handler result got %v, want *nodejs.Error containing 'encode handler badmarshal result'", err)
	}

	// Unserializable JS arguments to host.call reject cleanly without crashing the host
	okHandlerFn := callBadArgFn.Handle("ok", func(_ context.Context, _ json.RawMessage) (any, error) {
		return "ok", nil
	})
	for _, kind := range []string{"function", "bigint"} {
		_, err = nodejs.Call(t.Context(), rt, okHandlerFn, badArgRequest{Kind: kind})
		jsErr = nil
		if !errors.As(err, &jsErr) {
			t.Fatalf("unserializable host.call(%s) got %v, want *nodejs.Error", kind, err)
		}
	}
	if reply, err := nodejs.Call(t.Context(), rt, greetFn, greetRequest{Name: "Alive"}); err != nil || reply.Text != "Hello Alive" {
		t.Fatalf("host did not stay alive after unserializable host.call: (%+v, %v)", reply, err)
	}

	// Parallel Promise.all handlers
	parFn := parallelHndFn.
		Handle("first", func(_ context.Context, _ json.RawMessage) (any, error) {
			time.Sleep(30 * time.Millisecond)
			return "one", nil
		}).
		Handle("second", func(_ context.Context, _ json.RawMessage) (any, error) {
			return "two", nil
		})
	parReply, err := nodejs.Call(t.Context(), rt, parFn, struct{}{})
	if err != nil {
		t.Fatalf("parallel handlers failed: %v", err)
	}
	if parReply.First != "one" || parReply.Second != "two" {
		t.Fatalf("got %+v, want {one two}", parReply)
	}

	// Output capture (stdout + stderr)
	var out bytes.Buffer
	okRes, err := nodejs.Call(t.Context(), rt, emitOutputFn.Output(&out), struct{}{})
	if err != nil || !okRes.OK {
		t.Fatalf("emitOutput failed: (%+v, %v)", okRes, err)
	}
	if !strings.Contains(out.String(), "stdout-line") || !strings.Contains(out.String(), "stderr-line") {
		t.Fatalf("captured output %q missing expected lines", out.String())
	}

	// process.exit(3)
	_, err = nodejs.Call(t.Context(), rt, exitCodeFn, exitCodeRequest{Code: 3})
	if err == nil || !strings.Contains(err.Error(), "JavaScript exited with code 3 before returning") {
		t.Fatalf("exitCode(3) got %v", err)
	}

	// Embedded library from fstest.MapFS
	memFS := fstest.MapFS{
		"scripts/add.cjs": &fstest.MapFile{
			Data: []byte("module.exports = { add(req) { return { sum: req.a + req.b }; } };\n"),
		},
	}
	type addReq struct {
		A int `json:"a"`
		B int `json:"b"`
	}
	type addRes struct {
		Sum int `json:"sum"`
	}
	addFn := nodejs.Bind[addReq, addRes](nodejs.Embedded(memFS, "scripts").Module("add.cjs"), "add")
	sumRes, err := nodejs.Call(t.Context(), rt, addFn, addReq{A: 2, B: 3})
	if err != nil || sumRes.Sum != 5 {
		t.Fatalf("embedded library add failed: (%+v, %v)", sumRes, err)
	}
}

func TestProgramsAndNodejsTest(t *testing.T) {
	requireNode(t)

	// Reject File starting with '-'
	if _, err := (nodejs.Program{File: "-e"}).Command(t.Context()); err == nil {
		t.Fatal("expected error for File='-e'")
	}

	// Exact cmd.Args with permissions, ChildProcess, StrictRejections, CheckOnly
	dir := t.TempDir()
	insideFile := filepath.Join(dir, "inside.cjs")
	cmd := nodejstest.Program(t, nodejs.Program{
		File: insideFile,
		Args: []string{"arg1"},
		Permissions: &nodejs.Permissions{
			FSRead:       []string{dir},
			ChildProcess: true,
		},
		StrictRejections: true,
		CheckOnly:        true,
	})
	gotArgs := cmd.Args[1:]
	if len(gotArgs) != 7 {
		t.Fatalf("unexpected args %v (len %d)", gotArgs, len(gotArgs))
	}
	if gotArgs[0] != "--permission" && gotArgs[0] != "--experimental-permission" {
		t.Fatalf("unexpected permission flag: %q", gotArgs[0])
	}
	wantTail := []string{
		"--allow-fs-read=" + dir,
		"--allow-child-process",
		"--unhandled-rejections=strict",
		"--check",
		insideFile,
		"arg1",
	}
	if !slices.Equal(gotArgs[1:], wantTail) {
		t.Fatalf("got args[1:] = %v, want %v", gotArgs[1:], wantTail)
	}

	// File outside FSRead gets its own --allow-fs-read=<File>
	outsideDir := t.TempDir()
	outsideFile := filepath.Join(outsideDir, "outside.cjs")
	cmdOutside := nodejstest.Program(t, nodejs.Program{
		File: outsideFile,
		Permissions: &nodejs.Permissions{
			FSRead: []string{dir},
		},
	})
	wantOutsideTail := []string{
		"--allow-fs-read=" + dir,
		"--allow-fs-read=" + outsideFile,
		outsideFile,
	}
	if !slices.Equal(cmdOutside.Args[2:], wantOutsideTail) {
		t.Fatalf("got outside args[2:] = %v, want %v", cmdOutside.Args[2:], wantOutsideTail)
	}

	// CheckOnly fails on syntax error
	checkCmd := nodejstest.Program(t, nodejs.Program{
		File:      nodejstest.Script(t, "syntax_error.cjs", "function (\n"),
		CheckOnly: true,
	})
	if out, err := checkCmd.CombinedOutput(); err == nil {
		t.Fatalf("expected CheckOnly to fail on syntax_error.cjs, output: %s", out)
	}

	// Permissions{FSRead: [dir]} denies reading a file outside dir
	allowedDir := t.TempDir()
	secretDir := t.TempDir()
	secretPath := filepath.Join(secretDir, "secret.txt")
	if err := os.WriteFile(secretPath, []byte("top-secret"), 0o600); err != nil {
		t.Fatalf("write secret: %v", err)
	}
	permCmd := nodejstest.Program(t, nodejs.Program{
		File: nodejstest.Fixture(t, "read_file.cjs"),
		Args: []string{secretPath},
		Permissions: &nodejs.Permissions{
			FSRead: []string{allowedDir},
		},
	})
	permOut, err := permCmd.CombinedOutput()
	if err == nil || !strings.Contains(string(permOut), "ERR_ACCESS_DENIED") {
		t.Fatalf("expected ERR_ACCESS_DENIED, got err=%v output=%s", err, permOut)
	}

	// Nonexistent executable with Permissions fails with detection error
	_, err = (nodejs.Program{
		File:        insideFile,
		Executable:  "/nonexistent/node",
		Permissions: &nodejs.Permissions{FSRead: []string{dir}},
	}).Command(t.Context())
	if err == nil || !strings.Contains(err.Error(), "failed to detect Node.js permission support") {
		t.Fatalf("got %v, want 'failed to detect Node.js permission support'", err)
	}

	// nodejstest.Inline: process.argv[1] is first argument and require("./x.cjs") resolves from cmd.Dir
	workDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(workDir, "x.cjs"), []byte("module.exports = { ok: 42 };\n"), 0o600); err != nil {
		t.Fatalf("write x.cjs: %v", err)
	}
	inlineScript := nodejstest.Inline(t, `const x = require("./x.cjs"); process.stdout.write(process.argv[1] + ":" + x.ok);`)
	inlineCmd := nodejstest.Command(t, inlineScript, "hello")
	inlineCmd.Dir = workDir
	inlineOut, err := inlineCmd.CombinedOutput()
	if err != nil {
		t.Fatalf("inline command failed: %v: %s", err, inlineOut)
	}
	if string(inlineOut) != "hello:42" {
		t.Fatalf("got %q, want %q", string(inlineOut), "hello:42")
	}
}
