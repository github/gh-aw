// Package nodejs runs JavaScript files from Go through a managed Node.js runtime.
package nodejs

import (
	"bufio"
	"bytes"
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"reflect"
	"runtime"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/github/gh-aw/pkg/fileutil"
	"github.com/github/gh-aw/pkg/logger"
	"github.com/github/gh-aw/pkg/wireshape"
)

var log = logger.New("nodejs:runtime")

const stagedFilePerm fs.FileMode = 0o600

//go:embed host.cjs
var hostScript []byte

//go:embed worker.cjs
var workerScript []byte

// ErrUnavailable reports that the Node.js binary could not be located.
var ErrUnavailable = errors.New("node is required: install Node.js and ensure node is on PATH")

// ErrClosed reports that a Runtime was closed while a task was in flight.
var ErrClosed = errors.New("nodejs: runtime closed")

// ErrPermissionsUnsupported reports that the Node.js binary lacks permission model flags.
var ErrPermissionsUnsupported = errors.New("node permission support is required: install Node.js 20 or newer")

// Executable locates the node binary on PATH.
func Executable() (string, error) {
	nodePath, err := exec.LookPath("node")
	if err != nil {
		return "", ErrUnavailable
	}
	return nodePath, nil
}

// Options configures a dedicated Runtime.
type Options struct {
	Executable  string   // Trusted Node.js binary, name or path. Empty: "node" on PATH.
	Env         []string // Complete "K=V" environment of the process and its tasks. nil: the Go process environment without NODE_OPTIONS and NODE_PATH.
	Concurrency int      // Tasks running at once. 0: max(2, min(runtime.NumCPU(), 8)).
}

// Runtime owns one Node.js process and runs tasks in it.
type Runtime struct {
	mu      sync.Mutex
	options Options
	slots   chan struct{}
	proc    *hostProcess
}

var shared = New(Options{})

// Default returns the process-wide singleton Runtime.
func Default() *Runtime {
	return shared
}

// New creates a dedicated Runtime with its own Node.js process.
// The process starts on the runtime's first task.
func New(options Options) *Runtime {
	concurrency := options.Concurrency
	if concurrency <= 0 {
		concurrency = max(2, min(runtime.NumCPU(), 8))
	}
	opts := Options{
		Executable:  options.Executable,
		Env:         slices.Clone(options.Env),
		Concurrency: concurrency,
	}
	return &Runtime{
		options: opts,
		slots:   make(chan struct{}, concurrency),
	}
}

func (r *Runtime) detachProcess() *hostProcess {
	r.mu.Lock()
	defer r.mu.Unlock()
	proc := r.proc
	r.proc = nil
	return proc
}

// Close ends the runtime's Node.js process. A later task starts a new process.
func (r *Runtime) Close() error {
	proc := r.detachProcess()
	if proc == nil {
		return nil
	}
	return proc.close()
}

// Task represents an asynchronously dispatched JavaScript call.
type Task[Res any] struct {
	done chan struct{}
	res  Res
	err  error
}

// Done returns a channel that is closed when the task has finished.
func (t *Task[Res]) Done() <-chan struct{} {
	return t.done
}

// Wait blocks until the task finishes and returns its result and error.
// It is repeatable and safe for concurrent use.
func (t *Task[Res]) Wait() (Res, error) {
	<-t.done
	return t.res, t.err
}

// Call dispatches fn with request on r and waits for it to finish.
// Cancelling ctx terminates the worker isolate and returns ctx.Err() promptly;
// note that worker.terminate() cannot interrupt a synchronous child process
// (such as execFileSync), which finishes on its own timeout or on Runtime.Close.
func Call[Req, Res any](ctx context.Context, r *Runtime, fn Func[Req, Res], request Req) (Res, error) {
	return run(ctx, r, fn, request)
}

// Dispatch starts fn with request on r and returns a Task without waiting.
// Cancelling ctx terminates the worker isolate and causes Wait to return ctx.Err();
// note that worker.terminate() cannot interrupt a synchronous child process
// (such as execFileSync), which finishes on its own timeout or on Runtime.Close.
func Dispatch[Req, Res any](ctx context.Context, r *Runtime, fn Func[Req, Res], request Req) *Task[Res] {
	task := &Task[Res]{
		done: make(chan struct{}),
	}
	go func() {
		defer func() {
			if rec := recover(); rec != nil {
				task.err = fmt.Errorf("nodejs: task panicked: %v", rec)
			}
			close(task.done)
		}()
		task.res, task.err = run(ctx, r, fn, request)
	}()
	return task
}

// Library is a root of JavaScript modules, either embedded or on disk.
type Library struct {
	fsys fs.FS
	dir  string
	path string
}

// Embedded creates a Library backed by dir inside fsys.
func Embedded(fsys fs.FS, dir string) *Library {
	return &Library{
		fsys: fsys,
		dir:  path.Clean(dir),
	}
}

// Dir creates a Library backed by an on-disk directory.
func Dir(dirPath string) *Library {
	return &Library{
		path: dirPath,
	}
}

// Module returns a Module handle for a slash-separated path below the library root.
func (l *Library) Module(name string) Module {
	return Module{
		lib:  l,
		name: name,
	}
}

// Module identifies one JavaScript file within a Library.
type Module struct {
	lib  *Library
	name string
}

// Handler is a Go callback invoked from JavaScript via host.call(name, args).
type Handler func(ctx context.Context, args json.RawMessage) (any, error)

// Error is an error thrown by JavaScript during a task.
type Error struct {
	Name    string `json:"name"`
	Code    string `json:"code"`
	Message string `json:"message"`
	Stack   string `json:"stack"`
}

// Error implements the error interface.
func (e *Error) Error() string {
	if e.Message != "" {
		return e.Message
	}
	return e.Name
}

type wireShape struct {
	Required []string `json:"required"`
	Optional []string `json:"optional"`
}

// Func describes a bound exported JavaScript function.
type Func[Req, Res any] struct {
	module        Module
	export        string
	requestShape  *wireShape
	responseShape *wireShape
	env           []string
	output        io.Writer
	handlers      map[string]Handler
}

// Bind describes an exported JavaScript function and infers its wire shapes from Req and Res.
func Bind[Req, Res any](module Module, export string) Func[Req, Res] {
	if module.lib == nil || module.name == "" {
		panic("nodejs.Bind: module is zero") //nolint:panicinlibrarycode // Bind panics on programmer error, like regexp.MustCompile
	}
	if export == "" {
		panic("nodejs.Bind: export is empty") //nolint:panicinlibrarycode // Bind panics on programmer error, like regexp.MustCompile
	}
	reqShape, err := inferWireShape(reflect.TypeFor[Req]())
	if err != nil {
		panic(fmt.Sprintf("nodejs.Bind: request shape: %v", err)) //nolint:panicinlibrarycode // Bind panics on programmer error, like regexp.MustCompile
	}
	resShape, err := inferWireShape(reflect.TypeFor[Res]())
	if err != nil {
		panic(fmt.Sprintf("nodejs.Bind: response shape: %v", err)) //nolint:panicinlibrarycode // Bind panics on programmer error, like regexp.MustCompile
	}
	return Func[Req, Res]{
		module:        module,
		export:        export,
		requestShape:  reqShape,
		responseShape: resShape,
	}
}

func inferWireShape(t reflect.Type) (*wireShape, error) {
	if t == nil {
		return nil, nil
	}
	if t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	if t.Kind() != reflect.Struct {
		return nil, nil
	}
	shape, err := wireshape.Infer(t)
	if err != nil {
		return nil, err
	}
	req := shape.Required
	if req == nil {
		req = []string{}
	}
	opt := shape.Optional
	if opt == nil {
		opt = []string{}
	}
	return &wireShape{
		Required: req,
		Optional: opt,
	}, nil
}

// Env returns a copy of f with the given complete "K=V" environment.
func (f Func[Req, Res]) Env(env []string) Func[Req, Res] {
	f.env = slices.Clone(env)
	return f
}

// Output returns a copy of f that writes task stdout and stderr text to w.
func (f Func[Req, Res]) Output(w io.Writer) Func[Req, Res] {
	f.output = w
	return f
}

// Handle returns a copy of f with handler h registered under name.
func (f Func[Req, Res]) Handle(name string, h Handler) Func[Req, Res] {
	copied := make(map[string]Handler, len(f.handlers)+1)
	maps.Copy(copied, f.handlers)
	copied[name] = h
	f.handlers = copied
	return f
}

type nestedDispatchKey struct{}

func withNestedDispatch(ctx context.Context) context.Context {
	return context.WithValue(ctx, nestedDispatchKey{}, true)
}

func isNestedDispatch(ctx context.Context) bool {
	v, _ := ctx.Value(nestedDispatchKey{}).(bool)
	return v
}

func defaultEnv() []string {
	raw := os.Environ()
	filtered := make([]string, 0, len(raw))
	for _, entry := range raw {
		key, _, _ := strings.Cut(entry, "=")
		if strings.EqualFold(key, "NODE_OPTIONS") || strings.EqualFold(key, "NODE_PATH") {
			continue
		}
		filtered = append(filtered, entry)
	}
	return filtered
}

func (r *Runtime) resolveTaskEnv(funcEnv []string) []string {
	if funcEnv != nil {
		return funcEnv
	}
	if r.options.Env != nil {
		return r.options.Env
	}
	return defaultEnv()
}

type callPayload struct {
	File          string          `json:"file"`
	Export        string          `json:"export"`
	Request       json.RawMessage `json:"request"`
	RequestShape  *wireShape      `json:"request_shape"`
	ResponseShape *wireShape      `json:"response_shape"`
	Env           []string        `json:"env"`
	Handlers      []string        `json:"handlers"`
}

type hostOutFrame struct {
	ID     int64        `json:"id"`
	Call   *callPayload `json:"call,omitempty"`
	Cancel bool         `json:"cancel,omitempty"`
	Reply  *int64       `json:"reply,omitempty"`
	Result any          `json:"result,omitempty"`
	Error  *string      `json:"error,omitempty"`
}

type hostInFrame struct {
	Ready  string          `json:"ready"`
	ID     int64           `json:"id"`
	Output *string         `json:"output"`
	Invoke *int64          `json:"invoke"`
	Name   string          `json:"name"`
	Args   json.RawMessage `json:"args"`
	Result json.RawMessage `json:"result"`
	Error  *Error          `json:"error"`
}

type taskOutcome struct {
	result json.RawMessage
	err    error
}

type activeTask struct {
	id          int64
	ctx         context.Context
	handlers    map[string]Handler
	outputMu    sync.Mutex
	output      io.Writer
	outputMuted bool
	done        chan taskOutcome
	releaseOnce sync.Once
	releaseFn   func()
}

func (t *activeTask) writeOutput(text string) {
	t.outputMu.Lock()
	defer t.outputMu.Unlock()
	if t.outputMuted || t.output == nil {
		return
	}
	_, _ = io.WriteString(t.output, text)
}

func (t *activeTask) muteOutput() {
	t.outputMu.Lock()
	defer t.outputMu.Unlock()
	t.outputMuted = true
}

func (t *activeTask) releaseSlot() {
	t.releaseOnce.Do(func() {
		if t.releaseFn != nil {
			t.releaseFn()
		}
	})
}

func (t *activeTask) finish(outcome taskOutcome) {
	t.releaseSlot()
	select {
	case t.done <- outcome:
	default:
	}
}

type tailBuffer struct {
	mu  sync.Mutex
	max int
	buf []byte
}

func newTailBuffer(maxBytes int) *tailBuffer {
	return &tailBuffer{max: maxBytes}
}

func (tb *tailBuffer) Write(p []byte) (int, error) {
	tb.mu.Lock()
	defer tb.mu.Unlock()
	tb.buf = append(tb.buf, p...)
	if len(tb.buf) > tb.max {
		tb.buf = append(tb.buf[:0], tb.buf[len(tb.buf)-tb.max:]...)
	}
	return len(p), nil
}

func (tb *tailBuffer) String() string {
	tb.mu.Lock()
	defer tb.mu.Unlock()
	return strings.TrimSpace(string(tb.buf))
}

type hostProcess struct {
	owner      *Runtime
	cmd        *exec.Cmd
	stdin      io.WriteCloser
	closeOnce  sync.Once
	writeMu    sync.Mutex
	staging    string
	stderrTail *tailBuffer

	libsMu     sync.Mutex
	stagedLibs map[*Library]string
	nextLib    int

	tasksMu sync.Mutex
	tasks   map[int64]*activeTask
	nextID  int64
	exited  bool
	exitErr error

	closing atomic.Bool
	done    chan struct{}
}

func (r *Runtime) ensureProcess() (*hostProcess, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.proc != nil {
		return r.proc, nil
	}
	proc, err := r.startProcess()
	if err != nil {
		return nil, err
	}
	r.proc = proc
	return proc, nil
}

func (r *Runtime) startProcess() (*hostProcess, error) {
	var nodePath string
	var err error
	if r.options.Executable == "" {
		nodePath, err = Executable()
		if err != nil {
			return nil, err
		}
	} else {
		nodePath, err = exec.LookPath(r.options.Executable)
		if err != nil {
			return nil, ErrUnavailable
		}
	}
	nodeDir, nodeName := filepath.Split(nodePath)
	if nodeDir == "" {
		nodeDir = "."
	}
	nodeDir, err = filepath.EvalSymlinks(nodeDir)
	if err != nil {
		return nil, fmt.Errorf("nodejs: runtime failed to start: %w", err)
	}
	nodeDir, err = filepath.Abs(nodeDir)
	if err != nil {
		return nil, fmt.Errorf("nodejs: runtime failed to start: %w", err)
	}
	nodePath = filepath.Join(nodeDir, nodeName)
	nodePath, err = fileutil.ValidateExecutablePath(nodePath)
	if err != nil {
		return nil, fmt.Errorf("nodejs: runtime failed to start: %w", err)
	}

	tempDir, err := filepath.EvalSymlinks(os.TempDir())
	if err != nil {
		return nil, fmt.Errorf("nodejs: runtime failed to start: %w", err)
	}
	tempDir, err = filepath.Abs(tempDir)
	if err != nil {
		return nil, fmt.Errorf("nodejs: runtime failed to start: %w", err)
	}
	tempDir, err = fileutil.ValidateAbsolutePath(tempDir)
	if err != nil {
		return nil, fmt.Errorf("nodejs: runtime failed to start: %w", err)
	}
	staging, err := os.MkdirTemp(tempDir, "gh-aw-nodejs-")
	if err != nil {
		return nil, fmt.Errorf("nodejs: runtime failed to start: %w", err)
	}
	hostPath := filepath.Join(staging, "host.cjs")
	workerPath := filepath.Join(staging, "worker.cjs")
	if _, err := fileutil.ValidateAbsolutePath(staging); err != nil {
		_ = os.RemoveAll(staging)
		return nil, fmt.Errorf("nodejs: runtime failed to start: %w", err)
	}
	if _, err := fileutil.ValidateAbsolutePath(hostPath); err != nil {
		_ = os.RemoveAll(staging)
		return nil, fmt.Errorf("nodejs: runtime failed to start: %w", err)
	}
	if err := os.WriteFile(hostPath, hostScript, stagedFilePerm); err != nil {
		_ = os.RemoveAll(staging)
		return nil, fmt.Errorf("nodejs: runtime failed to start: %w", err)
	}
	if err := os.WriteFile(workerPath, workerScript, stagedFilePerm); err != nil {
		_ = os.RemoveAll(staging)
		return nil, fmt.Errorf("nodejs: runtime failed to start: %w", err)
	}

	// #nosec G204 -- nodePath is the validated trusted override or the PATH-resolved node;
	// hostPath and staging are validated absolute paths in a private temporary directory.
	// The arguments are passed directly without a shell.
	cmd := exec.Command(nodePath, hostPath, staging)
	cmd.Dir = staging
	if r.options.Env != nil {
		cmd.Env = slices.Clone(r.options.Env)
	} else {
		cmd.Env = defaultEnv()
	}
	configureHostProcess(cmd)

	stdin, err := cmd.StdinPipe()
	if err != nil {
		_ = os.RemoveAll(staging)
		return nil, fmt.Errorf("nodejs: runtime failed to start: %w", err)
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		_ = os.RemoveAll(staging)
		return nil, fmt.Errorf("nodejs: runtime failed to start: %w", err)
	}
	stderr, err := cmd.StderrPipe()
	if err != nil {
		_ = os.RemoveAll(staging)
		return nil, fmt.Errorf("nodejs: runtime failed to start: %w", err)
	}

	if err := cmd.Start(); err != nil {
		_ = os.RemoveAll(staging)
		return nil, fmt.Errorf("nodejs: runtime failed to start: %w", err)
	}

	proc := &hostProcess{
		owner:      r,
		cmd:        cmd,
		stdin:      stdin,
		staging:    staging,
		stderrTail: newTailBuffer(4096),
		stagedLibs: make(map[*Library]string),
		tasks:      make(map[int64]*activeTask),
		done:       make(chan struct{}),
	}

	stderrDone := make(chan struct{})
	go func() {
		defer func() {
			if rec := recover(); rec != nil {
				log.Printf("stderr reader panicked: %v", rec)
			}
			close(stderrDone)
		}()
		reader := bufio.NewReader(stderr)
		for {
			line, readErr := reader.ReadBytes('\n')
			if len(line) > 0 {
				_, _ = proc.stderrTail.Write(line)
				log.Printf("stderr: %s", strings.TrimRight(string(line), "\r\n"))
			}
			if readErr != nil {
				return
			}
		}
	}()

	stdoutReader := bufio.NewReader(stdout)
	type lineResult struct {
		line []byte
		err  error
	}
	firstLineCh := make(chan lineResult, 1)
	go func() {
		defer func() {
			if rec := recover(); rec != nil {
				firstLineCh <- lineResult{err: fmt.Errorf("handshake reader panicked: %v", rec)}
			}
		}()
		line, readErr := stdoutReader.ReadBytes('\n')
		firstLineCh <- lineResult{line: line, err: readErr}
	}()

	timer := time.NewTimer(10 * time.Second)
	defer timer.Stop()

	failStart := func(cause error) (*hostProcess, error) {
		_ = stdin.Close()
		killHostProcess(cmd)
		<-stderrDone
		_ = cmd.Wait()
		_ = os.RemoveAll(staging)
		if tail := proc.stderrTail.String(); tail != "" {
			return nil, fmt.Errorf("nodejs: runtime failed to start: %s", tail)
		}
		return nil, fmt.Errorf("nodejs: runtime failed to start: %w", cause)
	}

	var first lineResult
	select {
	case first = <-firstLineCh:
	case <-timer.C:
		return failStart(errors.New("handshake timed out"))
	}

	trimmed := bytes.TrimSpace(first.line)
	if len(trimmed) == 0 {
		cause := first.err
		if cause == nil {
			cause = errors.New("empty handshake")
		}
		return failStart(cause)
	}

	var readyFrame hostInFrame
	if err := json.Unmarshal(trimmed, &readyFrame); err != nil || readyFrame.Ready == "" {
		if err == nil {
			err = fmt.Errorf("unexpected handshake frame: %s", string(trimmed))
		}
		return failStart(err)
	}

	log.Printf("started host pid=%d node=%s", cmd.Process.Pid, readyFrame.Ready)

	go proc.readLoop(stdoutReader, stderrDone)
	return proc, nil
}

func (p *hostProcess) readLoop(stdoutReader *bufio.Reader, stderrDone <-chan struct{}) {
	defer close(p.done)

	for {
		line, err := stdoutReader.ReadBytes('\n')
		trimmed := bytes.TrimSpace(line)
		if len(trimmed) > 0 {
			var frame hostInFrame
			if unmarshalErr := json.Unmarshal(trimmed, &frame); unmarshalErr != nil {
				log.Printf("invalid JSON frame from host: %v", unmarshalErr)
				killHostProcess(p.cmd)
				break
			}
			p.dispatchFrame(&frame)
		}
		if err != nil {
			break
		}
	}

	<-stderrDone
	waitErr := p.cmd.Wait()

	var exitErr error
	if p.closing.Load() {
		exitErr = ErrClosed
	} else {
		tail := p.stderrTail.String()
		if tail != "" {
			exitErr = fmt.Errorf("nodejs: runtime exited during call: %s", tail)
		} else if waitErr != nil {
			exitErr = fmt.Errorf("nodejs: runtime exited during call: %w", waitErr)
		} else {
			exitErr = errors.New("nodejs: runtime exited during call")
		}
	}

	remaining := p.markExited(exitErr)
	p.owner.clearProcess(p)
	for _, task := range remaining {
		task.finish(taskOutcome{err: exitErr})
	}

	if !p.closing.Load() {
		_ = os.RemoveAll(p.staging)
	}
}

func (r *Runtime) clearProcess(p *hostProcess) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.proc == p {
		r.proc = nil
	}
}

func (p *hostProcess) markExited(exitErr error) []*activeTask {
	p.tasksMu.Lock()
	defer p.tasksMu.Unlock()
	p.exited = true
	p.exitErr = exitErr
	remaining := make([]*activeTask, 0, len(p.tasks))
	for id, task := range p.tasks {
		remaining = append(remaining, task)
		delete(p.tasks, id)
	}
	return remaining
}

func (p *hostProcess) lookupTask(id int64) *activeTask {
	p.tasksMu.Lock()
	defer p.tasksMu.Unlock()
	return p.tasks[id]
}

func (p *hostProcess) takeTask(id int64) *activeTask {
	p.tasksMu.Lock()
	defer p.tasksMu.Unlock()
	task := p.tasks[id]
	delete(p.tasks, id)
	return task
}

func (p *hostProcess) recordedExitErr() error {
	p.tasksMu.Lock()
	defer p.tasksMu.Unlock()
	return p.exitErr
}

func (p *hostProcess) dispatchFrame(frame *hostInFrame) {
	if frame.Output != nil {
		if task := p.lookupTask(frame.ID); task != nil {
			task.writeOutput(*frame.Output)
		}
		return
	}

	if frame.Invoke != nil {
		if task := p.lookupTask(frame.ID); task != nil {
			go p.invokeHandler(task, *frame.Invoke, frame.Name, frame.Args)
		}
		return
	}

	// Final frame: result or error.
	task := p.takeTask(frame.ID)
	if task == nil {
		return
	}
	if frame.Error != nil {
		task.finish(taskOutcome{err: frame.Error})
		return
	}
	task.finish(taskOutcome{result: frame.Result})
}

func (p *hostProcess) invokeHandler(task *activeTask, invokeID int64, name string, args json.RawMessage) {
	reply := hostOutFrame{
		ID:    task.id,
		Reply: &invokeID,
	}

	h, ok := task.handlers[name]
	if !ok {
		msg := "unknown Go handler: " + name
		reply.Error = &msg
		_ = p.writeFrame(reply)
		return
	}

	var (
		res any
		err error
	)
	func() {
		defer func() {
			if rec := recover(); rec != nil {
				err = fmt.Errorf("handler %s panicked: %v", name, rec)
			}
		}()
		res, err = h(withNestedDispatch(task.ctx), args)
	}()

	if err != nil {
		msg := err.Error()
		reply.Error = &msg
	} else {
		encoded, marshalErr := json.Marshal(res)
		if marshalErr != nil {
			msg := fmt.Sprintf("encode handler %s result: %v", name, marshalErr)
			reply.Error = &msg
		} else {
			reply.Result = json.RawMessage(encoded)
		}
	}
	_ = p.writeFrame(reply)
}

func (p *hostProcess) writeFrame(frame hostOutFrame) error {
	data, err := json.Marshal(frame)
	if err != nil {
		return err
	}
	data = append(data, '\n')
	p.writeMu.Lock()
	defer p.writeMu.Unlock()
	_, err = p.stdin.Write(data)
	return err
}

func (p *hostProcess) registerTask(task *activeTask) (int64, error) {
	p.tasksMu.Lock()
	defer p.tasksMu.Unlock()
	if p.exited {
		return 0, p.exitErr
	}
	p.nextID++
	id := p.nextID
	task.id = id
	p.tasks[id] = task
	return id, nil
}

func (p *hostProcess) removeTask(id int64) {
	p.tasksMu.Lock()
	defer p.tasksMu.Unlock()
	delete(p.tasks, id)
}

func (p *hostProcess) resolveModule(mod Module) (string, error) {
	lib := mod.lib
	if lib.fsys == nil {
		return filepath.Abs(filepath.Join(lib.path, filepath.FromSlash(mod.name)))
	}

	p.libsMu.Lock()
	defer p.libsMu.Unlock()
	if staged, ok := p.stagedLibs[lib]; ok {
		return filepath.Join(staged, filepath.FromSlash(mod.name)), nil
	}
	p.nextLib++
	dst := filepath.Join(p.staging, fmt.Sprintf("lib%d", p.nextLib))
	sub, err := fs.Sub(lib.fsys, lib.dir)
	if err != nil {
		return "", fmt.Errorf("nodejs: stage library: %w", err)
	}
	if err := os.CopyFS(dst, sub); err != nil {
		return "", fmt.Errorf("nodejs: stage library: %w", err)
	}
	p.stagedLibs[lib] = dst
	return filepath.Join(dst, filepath.FromSlash(mod.name)), nil
}

func (p *hostProcess) closeStdin() {
	p.closeOnce.Do(func() {
		_ = p.stdin.Close()
	})
}

func (p *hostProcess) close() error {
	p.closing.Store(true)
	p.closeStdin()

	timer := time.NewTimer(2 * time.Second)
	defer timer.Stop()
	select {
	case <-p.done:
	case <-timer.C:
		killHostProcess(p.cmd)
		<-p.done
	}
	return os.RemoveAll(p.staging)
}

func run[Req, Res any](ctx context.Context, r *Runtime, fn Func[Req, Res], request Req) (Res, error) {
	var zero Res
	if fn.module.lib == nil || fn.module.name == "" || fn.export == "" {
		return zero, errors.New("nodejs: function is not bound; create it with nodejs.Bind")
	}

	reqBytes, err := json.Marshal(request)
	if err != nil {
		return zero, fmt.Errorf("nodejs: encode request: %w", err)
	}

	var releaseFn func()
	if !isNestedDispatch(ctx) {
		select {
		case r.slots <- struct{}{}:
			releaseFn = func() { <-r.slots }
		case <-ctx.Done():
			return zero, ctx.Err()
		}
	}

	task := &activeTask{
		ctx:       ctx,
		handlers:  fn.handlers,
		output:    fn.output,
		done:      make(chan taskOutcome, 1),
		releaseFn: releaseFn,
	}

	proc, err := r.ensureProcess()
	if err != nil {
		task.releaseSlot()
		return zero, err
	}

	moduleFile, err := proc.resolveModule(fn.module)
	if err != nil {
		task.releaseSlot()
		return zero, err
	}

	id, err := proc.registerTask(task)
	if err != nil {
		task.releaseSlot()
		return zero, err
	}

	handlerNames := make([]string, 0, len(fn.handlers))
	for name := range fn.handlers {
		handlerNames = append(handlerNames, name)
	}

	callFrame := hostOutFrame{
		ID: id,
		Call: &callPayload{
			File:          moduleFile,
			Export:        fn.export,
			Request:       reqBytes,
			RequestShape:  fn.requestShape,
			ResponseShape: fn.responseShape,
			Env:           r.resolveTaskEnv(fn.env),
			Handlers:      handlerNames,
		},
	}

	if err := proc.writeFrame(callFrame); err != nil {
		proc.removeTask(id)
		task.releaseSlot()
		// If the process already exited, prefer its exit error.
		select {
		case <-proc.done:
			if exitErr := proc.recordedExitErr(); exitErr != nil {
				return zero, exitErr
			}
		default:
		}
		return zero, fmt.Errorf("nodejs: send call: %w", err)
	}

	select {
	case outcome := <-task.done:
		if outcome.err != nil {
			return zero, outcome.err
		}
		var result Res
		if err := json.Unmarshal(outcome.result, &result); err != nil {
			return zero, fmt.Errorf("nodejs: decode response: %w", err)
		}
		return result, nil
	case <-ctx.Done():
		task.muteOutput()
		_ = proc.writeFrame(hostOutFrame{ID: id, Cancel: true})
		return zero, ctx.Err()
	}
}
