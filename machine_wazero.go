//go:build !js

package duckdbwasm

import (
	"context"
	"crypto/rand"
	_ "embed"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"sync"
	"time"

	"github.com/tetratelabs/wazero"
	"github.com/tetratelabs/wazero/api"
	"github.com/tetratelabs/wazero/experimental"
	"github.com/tetratelabs/wazero/sys"
)

// This file runs the module under wazero, which is how the package works on
// every target that is not a browser. That build exists for the tests, so
// that go test ./... runs the same module on any computer (D2).
//
// wazero runs the module with its interpreter. Its compiler breaks the
// exceptions of DuckDB, and it takes seconds to compile the module (D9).

// engine is the wazero state that every machine shares: one runtime, with
// the host modules and the compiled module. Each machine is an instance of
// that module.
// wasmModule is DuckDB and wasm/xo.cpp, built by wasm/build.sh with zig.
// Only this build embeds it. A browser build fetches it (D13).
//
//go:embed wasm/duckdb.wasm
var wasmModule []byte

var engine struct {
	once     sync.Once
	rt       wazero.Runtime
	compiled wazero.CompiledModule
	err      error

	// machines maps an instance to the function that tells it whether a
	// connection is canceled, for xo_interrupted.
	machines sync.Map // api.Module to func(int32) bool

	// bodies maps an instance to the body of its last xo_http_get, until
	// xo_http_body takes it.
	bodies sync.Map // api.Module to []byte
}

// The WASI error numbers that the host returns.
const (
	wasiSuccess = 0
	wasiBadf    = 8
	wasiNosys   = 52
)

// setup compiles the module and instantiates the host modules once for each
// process.
func setup(ctx context.Context) error {
	engine.once.Do(func() {
		if err := checkModule(wasmModule); err != nil {
			engine.err = fmt.Errorf("checking the embedded module: %w", err)
			return
		}
		cfg := wazero.NewRuntimeConfigInterpreter().
			WithCoreFeatures(api.CoreFeaturesV2 | experimental.CoreFeaturesExceptionHandling)
		// The runtime lives as long as the process, so it gets a context of
		// its own and not one that ends.
		rt := wazero.NewRuntimeWithConfig(context.WithoutCancel(ctx), cfg)
		compiled, err := rt.CompileModule(ctx, wasmModule)
		if err != nil {
			engine.err = fmt.Errorf("compiling the module: %w", err)
			return
		}
		if err := hostEnv(ctx, rt); err != nil {
			engine.err = err
			return
		}
		if err := hostWASI(ctx, rt, compiled); err != nil {
			engine.err = err
			return
		}
		engine.rt, engine.compiled = rt, compiled
	})
	return engine.err
}

// hostEnv instantiates the functions of xo.cpp that the module imports.
func hostEnv(ctx context.Context, rt wazero.Runtime) error {
	_, err := rt.NewHostModuleBuilder("env").
		NewFunctionBuilder().
		WithGoFunction(api.GoFunc(func(_ context.Context, stack []uint64) {
			stack[0] = api.EncodeF64(float64(time.Now().UnixMilli()))
		}), nil, []api.ValueType{api.ValueTypeF64}).
		Export("xo_now").
		NewFunctionBuilder().
		WithGoModuleFunction(api.GoModuleFunc(func(_ context.Context, mod api.Module, stack []uint64) {
			var v uint64
			f, _ := engine.machines.Load(mod)
			if interrupted, ok := f.(func(int32) bool); ok && interrupted(api.DecodeI32(stack[0])) {
				v = 1
			}
			stack[0] = v
		}), []api.ValueType{api.ValueTypeI32}, []api.ValueType{api.ValueTypeI32}).
		Export("xo_interrupted").
		NewFunctionBuilder().
		WithGoModuleFunction(api.GoModuleFunc(httpGet), []api.ValueType{
			api.ValueTypeI32, api.ValueTypeI32, api.ValueTypeI32, api.ValueTypeI32,
		}, []api.ValueType{api.ValueTypeI32}).
		Export("xo_http_get").
		NewFunctionBuilder().
		WithGoModuleFunction(api.GoModuleFunc(httpBody), []api.ValueType{api.ValueTypeI32}, nil).
		Export("xo_http_body").
		Instantiate(ctx)
	if err != nil {
		return fmt.Errorf("instantiating the host functions: %w", err)
	}
	return nil
}

// httpGet is xo_http_get of xo.cpp (D15).
func httpGet(ctx context.Context, mod api.Module, stack []uint64) {
	mem := mod.Memory()
	b, _ := mem.Read(api.DecodeU32(stack[0]), api.DecodeU32(stack[1]))
	timeout, out := api.DecodeI32(stack[2]), api.DecodeU32(stack[3])
	status, body, err := download(ctx, string(b), time.Duration(timeout)*time.Millisecond)
	if err != nil {
		status, body = 0, []byte(err.Error())
	}
	engine.bodies.Store(mod, body)
	mem.WriteUint32Le(out, uint32(len(body)))
	stack[0] = api.EncodeI32(int32(status))
}

// httpBody is xo_http_body of xo.cpp.
func httpBody(_ context.Context, mod api.Module, stack []uint64) {
	v, _ := engine.bodies.LoadAndDelete(mod)
	if body, ok := v.([]byte); ok {
		mod.Memory().Write(api.DecodeU32(stack[0]), body)
	}
}

// download gets the URL location and returns the status and the body. A
// timeout of 0 is none.
func download(ctx context.Context, location string, timeout time.Duration) (int, []byte, error) {
	if timeout > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, timeout)
		defer cancel()
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, location, http.NoBody)
	if err != nil {
		return 0, nil, fmt.Errorf("making the request: %w", err)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		// The error of DuckDB names the URL already.
		if e, ok := errors.AsType[*url.Error](err); ok {
			err = e.Err
		}
		return 0, nil, fmt.Errorf("sending the request: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return 0, nil, fmt.Errorf("reading the body: %w", err)
	}
	return resp.StatusCode, body, nil
}

// hostWASI instantiates the WASI functions that the module imports (D10). The
// module has no files, so most of them return ENOSYS. The host reads the list
// from the module, so that a new import does not break it.
func hostWASI(ctx context.Context, rt wazero.Runtime, compiled wazero.CompiledModule) error {
	b := rt.NewHostModuleBuilder("wasi_snapshot_preview1")
	for _, f := range compiled.ImportedFunctions() {
		module, name, _ := f.Import()
		if module != "wasi_snapshot_preview1" {
			continue
		}
		b = b.NewFunctionBuilder().
			WithGoModuleFunction(wasiFunc(name), f.ParamTypes(), f.ResultTypes()).
			Export(name)
	}
	if _, err := b.Instantiate(ctx); err != nil {
		return fmt.Errorf("instantiating the WASI functions: %w", err)
	}
	return nil
}

// wasiFunc returns the host function for the WASI function name.
func wasiFunc(name string) api.GoModuleFunc {
	switch name {
	case "environ_sizes_get", "args_sizes_get":
		return func(_ context.Context, mod api.Module, stack []uint64) {
			mem := mod.Memory()
			mem.WriteUint32Le(api.DecodeU32(stack[0]), 0)
			mem.WriteUint32Le(api.DecodeU32(stack[1]), 0)
			stack[0] = wasiSuccess
		}
	case "environ_get", "args_get", "sched_yield", "fd_close":
		return func(_ context.Context, _ api.Module, stack []uint64) {
			if len(stack) > 0 {
				stack[0] = wasiSuccess
			}
		}
	case "clock_time_get":
		return func(_ context.Context, mod api.Module, stack []uint64) {
			mod.Memory().WriteUint64Le(api.DecodeU32(stack[2]), uint64(time.Now().UnixNano()))
			stack[0] = wasiSuccess
		}
	case "random_get":
		return func(_ context.Context, mod api.Module, stack []uint64) {
			b := make([]byte, api.DecodeU32(stack[1]))
			_, _ = rand.Read(b)
			mod.Memory().Write(api.DecodeU32(stack[0]), b)
			stack[0] = wasiSuccess
		}
	case "fd_write":
		// Nothing reads the output, so the bytes are dropped, and the call
		// says that it wrote them all.
		return func(_ context.Context, mod api.Module, stack []uint64) {
			mem := mod.Memory()
			iovs, n, out := api.DecodeU32(stack[1]), api.DecodeU32(stack[2]), api.DecodeU32(stack[3])
			var total uint32
			for i := range n {
				l, _ := mem.ReadUint32Le(iovs + 8*i + 4)
				total += l
			}
			mem.WriteUint32Le(out, total)
			stack[0] = wasiSuccess
		}
	case "fd_prestat_get":
		// No directory is open, so the C library finds no files.
		return func(_ context.Context, _ api.Module, stack []uint64) {
			stack[0] = wasiBadf
		}
	case "proc_exit":
		return func(_ context.Context, _ api.Module, stack []uint64) {
			panic(sys.NewExitError(api.DecodeU32(stack[0])))
		}
	}
	return func(_ context.Context, _ api.Module, stack []uint64) {
		if len(stack) > 0 {
			stack[0] = wasiNosys
		}
	}
}

// machine is one instance of the module. It is not safe for concurrent use,
// and module holds the lock that makes it safe.
type machine struct {
	mod   api.Module
	mem   api.Memory
	fns   [fnCount]api.Function
	stack []uint64
}

// newMachine instantiates the module. interrupted reports whether the
// statement that a connection runs is canceled, and the module calls it while
// a statement runs.
func newMachine(ctx context.Context, interrupted func(id int32) bool) (*machine, error) {
	if err := setup(ctx); err != nil {
		return nil, err
	}
	// An empty name lets many instances of the module live in one runtime.
	mod, err := engine.rt.InstantiateModule(ctx, engine.compiled,
		wazero.NewModuleConfig().WithName("").WithStartFunctions())
	if err != nil {
		return nil, fmt.Errorf("instantiating the module: %w", err)
	}
	engine.machines.Store(mod, interrupted)
	m := &machine{mod: mod, mem: mod.Memory(), stack: make([]uint64, 8)}
	for i, name := range fnNames {
		if m.fns[i] = mod.ExportedFunction(name); m.fns[i] == nil {
			_ = m.close(ctx)
			return nil, fmt.Errorf("finding the export %s: %w", name, ErrModule)
		}
	}
	if init := mod.ExportedFunction("_initialize"); init != nil {
		if _, err := init.Call(ctx); err != nil {
			_ = m.close(ctx)
			return nil, fmt.Errorf("initializing the module: %w", err)
		}
	}
	return m, nil
}

// call calls an export. Every export takes and returns 32 bit integers.
func (m *machine) call(ctx context.Context, f fn, args ...uint32) (uint32, error) {
	for i, a := range args {
		m.stack[i] = uint64(a)
	}
	if err := m.fns[f].CallWithStack(ctx, m.stack); err != nil {
		return 0, fmt.Errorf("calling %s: %w: %w", fnNames[f], err, ErrModule)
	}
	return uint32(m.stack[0]), nil
}

// read copies n bytes from the memory of the module.
func (m *machine) read(ptr, n uint32) []byte {
	b, ok := m.mem.Read(ptr, n)
	if !ok {
		// A short read at the end of memory is what cstring does on purpose.
		size := m.mem.Size()
		if ptr < size {
			b, _ = m.mem.Read(ptr, size-ptr)
			return append([]byte(nil), b...)
		}
		panic(fmt.Sprintf("duckdbwasm: reading %d bytes at %#x is outside the memory of the module", n, ptr))
	}
	return append([]byte(nil), b...)
}

// write copies b into the memory of the module.
func (m *machine) write(ptr uint32, b []byte) {
	if len(b) > math.MaxUint32 || !m.mem.Write(ptr, b) {
		panic(fmt.Sprintf("duckdbwasm: writing %d bytes at %#x is outside the memory of the module", len(b), ptr))
	}
}

// close frees the instance and its memory.
func (m *machine) close(ctx context.Context) error {
	engine.machines.Delete(m.mod)
	engine.bodies.Delete(m.mod)
	return m.mod.Close(ctx)
}
