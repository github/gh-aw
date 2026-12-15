# nodejs Package

The `nodejs` package runs JavaScript from Go, either through a managed Node.js
runtime or directly as a script program. `Executable` finds Node.js on PATH;
`ErrUnavailable` reports that it is missing.

`New` creates a lazily started `Runtime` configured by `Options`; `Default`
returns a shared runtime. `Embedded` and `Dir` define module libraries, and
`Bind` binds a module export to typed request and response values. `Call`
waits for a result; `Dispatch` returns a `Task` whose `Wait` can be called
multiple times. Closing the runtime shuts down its host.

`Program` and `Command` run a JavaScript file directly, with options for
syntax checking and Node.js permissions. Permission support is checked for
the selected executable. Module calls use JSON messages and validate struct
wire shapes; JavaScript errors are returned as `*Error`.

The runtime uses worker threads to isolate calls. Task cancellation terminates
the worker but cannot interrupt a synchronous child process. The default
environment excludes `NODE_OPTIONS` and `NODE_PATH`.
