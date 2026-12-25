//go:build js

package duckdbwasm

import (
	"context"
	"fmt"
	"sync"
	"syscall/js"
)

// This file runs the module in the WebAssembly engine of the browser, next to
// the Go program, and not inside it. Go reaches the module through
// syscall/js, and the two have separate memories, so every byte that crosses
// is copied (D2).
//
// The module is not in the Go program. The first open fetches it from the
// URL that SetModuleURL sets, checks its SHA-256 and compiles it with
// WebAssembly.compile (D13). The functions that the module imports are
// written in JavaScript below, so no Go code runs while DuckDB runs.

// hostJS returns the imports of one instance. The argument is a function that
// returns the memory of the instance, which exists only after the instance
// does. The WASI functions are the same as those of machine_wazero.go (D10).
const hostJS = `
const memory = arguments[0], module = arguments[1];
const view = () => new DataView(memory().buffer);
const ok = 0, badf = 8, nosys = 52;
const known = {
  environ_sizes_get: (a, b) => { view().setUint32(a, 0, true); view().setUint32(b, 0, true); return ok; },
  args_sizes_get: (a, b) => { view().setUint32(a, 0, true); view().setUint32(b, 0, true); return ok; },
  environ_get: () => ok,
  args_get: () => ok,
  sched_yield: () => ok,
  fd_close: () => ok,
  clock_time_get: (id, precision, out) => {
    view().setBigUint64(out, BigInt(Date.now()) * 1000000n, true);
    return ok;
  },
  random_get: (ptr, n) => {
    const b = new Uint8Array(memory().buffer, ptr, n);
    for (let i = 0; i < n; i += 65536) crypto.getRandomValues(b.subarray(i, Math.min(n, i + 65536)));
    return ok;
  },
  fd_write: (fd, iovs, n, out) => {
    const v = view();
    let total = 0;
    for (let i = 0; i < n; i++) total += v.getUint32(iovs + 8 * i + 4, true);
    v.setUint32(out, total, true);
    return ok;
  },
  fd_prestat_get: () => badf,
  proc_exit: (code) => { throw new Error("duckdbwasm: the module exited with code " + code); },
};
const encode = (s) => new TextEncoder().encode(s);
// get downloads url and returns the status and the body. The status is 0 when
// there is no answer, and the body is then the reason. DuckDB waits for the
// answer, so the request is synchronous.
const get = (url, timeout) => {
  if (typeof XMLHttpRequest === "undefined") return [0, encode("this host has no XMLHttpRequest")];
  const xhr = new XMLHttpRequest();
  try {
    xhr.open("GET", url, false);
  } catch {
    return [0, encode("the URL is not valid")];
  }
  let binary = true;
  try {
    xhr.responseType = "arraybuffer";
    xhr.timeout = timeout;
  } catch {
    // The main thread of a page refuses both for a synchronous request. This
    // character set keeps each byte: 0x80 to 0xff become U+F780 to U+F7FF.
    binary = false;
    xhr.overrideMimeType("text/plain; charset=x-user-defined");
  }
  try {
    xhr.send();
  } catch (e) {
    if (e.name === "TimeoutError") return [0, encode("the server did not answer before the deadline")];
  }
  if (xhr.status === 0) {
    return [0, encode("the server did not answer, or it does not allow requests from a web page (CORS)")];
  }
  if (binary) return [xhr.status, new Uint8Array(xhr.response || 0)];
  const s = xhr.responseText, b = new Uint8Array(s.length);
  for (let i = 0; i < s.length; i++) {
    const c = s.charCodeAt(i);
    // A byte order mark overrides the character set, so s is the real text.
    if (c > 0x7f && (c < 0xf780 || c > 0xf7ff)) return [xhr.status, encode(s)];
    b[i] = c;
  }
  return [xhr.status, b];
};
let body = new Uint8Array(0);
const wasi = {};
for (const imp of WebAssembly.Module.imports(module)) {
  if (imp.module === "wasi_snapshot_preview1" && imp.kind === "function") {
    wasi[imp.name] = known[imp.name] || (() => nosys);
  }
}
return {
  env: {
    xo_now: Date.now,
    // Nothing can cancel a statement while it runs in a browser.
    xo_interrupted: () => 0,
    xo_http_get: (url, n, timeout, out) => {
      let status;
      [status, body] = get(new TextDecoder().decode(new Uint8Array(memory().buffer, url, n)), timeout);
      view().setUint32(out, body.length, true);
      return status;
    },
    xo_http_body: (ptr) => {
      new Uint8Array(memory().buffer).set(body, ptr >>> 0);
      body = new Uint8Array(0);
    },
  },
  wasi_snapshot_preview1: wasi,
};
`

// engine holds the compiled module and the function that makes the imports.
var engine struct {
	mu      sync.Mutex
	module  js.Value
	imports js.Value
}

// machine is one instance of the module. It is not safe for concurrent use,
// and module holds the lock that makes it safe.
type machine struct {
	mem js.Value
	fns [fnCount]js.Value
	u8  js.Value
}

// moduleLocation returns the URL of the module.
func moduleLocation() string {
	moduleURL.mu.Lock()
	defer moduleURL.mu.Unlock()
	if moduleURL.url == "" {
		return "duckdb.wasm"
	}
	return moduleURL.url
}

// compiledModule returns the compiled module and the function that makes its
// imports. It fetches, checks and compiles the module at the first call that
// succeeds. A failure is not kept, so the next open tries again.
func compiledModule(ctx context.Context) (js.Value, js.Value, error) {
	engine.mu.Lock()
	defer engine.mu.Unlock()
	if !engine.module.IsUndefined() {
		return engine.module, engine.imports, nil
	}
	url := moduleLocation()
	global := js.Global()
	resp, err := await(ctx, global.Call("fetch", url))
	if err != nil {
		return js.Undefined(), js.Undefined(), fmt.Errorf("fetching the module from %s: %w: %w", url, ErrFetch, err)
	}
	if !resp.Get("ok").Bool() {
		return js.Undefined(), js.Undefined(), fmt.Errorf("fetching the module from %s: status %d: %w", url, resp.Get("status").Int(), ErrFetch)
	}
	buf, err := await(ctx, resp.Call("arrayBuffer"))
	if err != nil {
		return js.Undefined(), js.Undefined(), fmt.Errorf("reading the module from %s: %w: %w", url, ErrFetch, err)
	}
	src := global.Get("Uint8Array").New(buf)
	b := make([]byte, src.Get("length").Int())
	js.CopyBytesToGo(b, src)
	if err := checkModule(b); err != nil {
		return js.Undefined(), js.Undefined(), fmt.Errorf("checking the module from %s: %w", url, err)
	}
	compiled, err := await(ctx, global.Get("WebAssembly").Call("compile", src))
	if err != nil {
		return js.Undefined(), js.Undefined(), fmt.Errorf("compiling the module from %s: %w", url, err)
	}
	engine.module, engine.imports = compiled, global.Get("Function").New(hostJS)
	return engine.module, engine.imports, nil
}

// newMachine instantiates the module. The browser runs one goroutine at a
// time, so nothing can cancel a statement while it runs, and interrupted is
// not used. Do not call this from a function that JavaScript calls, such as
// an event handler, because it waits for a promise, and a promise cannot
// settle until that function returns.
func newMachine(ctx context.Context, _ func(id int32) bool) (*machine, error) {
	compiled, host, err := compiledModule(ctx)
	if err != nil {
		return nil, err
	}
	m := new(machine)
	memory := js.FuncOf(func(js.Value, []js.Value) any { return m.mem })
	// The function lives as long as the instance, which the browser frees
	// when nothing points to it, so it is never released.
	imports := host.Invoke(memory, compiled)
	inst, err := await(ctx, js.Global().Get("WebAssembly").Call("instantiate", compiled, imports))
	if err != nil {
		return nil, fmt.Errorf("instantiating the module: %w", err)
	}
	exports := inst.Get("exports")
	m.mem = exports.Get("memory")
	for i, name := range fnNames {
		if m.fns[i] = exports.Get(name); m.fns[i].Type() != js.TypeFunction {
			return nil, fmt.Errorf("finding the export %s: %w", name, ErrModule)
		}
	}
	if init := exports.Get("_initialize"); init.Type() == js.TypeFunction {
		if _, err := m.invoke(init); err != nil {
			return nil, fmt.Errorf("initializing the module: %w", err)
		}
	}
	return m, nil
}

// await waits for a promise to settle and returns its value.
func await(ctx context.Context, p js.Value) (js.Value, error) {
	type result struct {
		v   js.Value
		err error
	}
	ch := make(chan result, 1)
	ok := js.FuncOf(func(_ js.Value, args []js.Value) any {
		ch <- result{v: args[0]}
		return nil
	})
	defer ok.Release()
	fail := js.FuncOf(func(_ js.Value, args []js.Value) any {
		ch <- result{err: js.Error{Value: args[0]}}
		return nil
	})
	defer fail.Release()
	p.Call("then", ok, fail)
	select {
	case r := <-ch:
		return r.v, r.err
	case <-ctx.Done():
		return js.Undefined(), ctx.Err()
	}
}

// call calls an export. Every export takes and returns 32 bit integers.
func (m *machine) call(_ context.Context, f fn, args ...uint32) (uint32, error) {
	vals := make([]any, len(args))
	for i, a := range args {
		vals[i] = int32(a)
	}
	r, err := m.invoke(m.fns[f], vals...)
	if err != nil {
		return 0, fmt.Errorf("calling %s: %w", fnNames[f], err)
	}
	return r, nil
}

// invoke calls a function of the module. A trap in the module is a
// JavaScript exception, which syscall/js raises as a panic, and invoke
// returns it as an error.
func (*machine) invoke(f js.Value, args ...any) (r uint32, err error) {
	defer func() {
		if p := recover(); p != nil {
			err = fmt.Errorf("%v: %w", p, ErrModule)
		}
	}()
	v := f.Invoke(args...)
	if v.Type() != js.TypeNumber {
		return 0, nil
	}
	return uint32(v.Int()), nil
}

// view returns a byte view of the memory of the module. A call that grows the
// memory detaches the old buffer, so the view is made again when that
// happened.
func (m *machine) view() js.Value {
	if m.u8.IsUndefined() || m.u8.Get("byteLength").Int() == 0 {
		m.u8 = js.Global().Get("Uint8Array").New(m.mem.Get("buffer"))
	}
	return m.u8
}

// read copies n bytes from the memory of the module. A read that passes the
// end of the memory stops there, which cstring needs.
func (m *machine) read(ptr, n uint32) []byte {
	v := m.view()
	size := uint32(v.Get("byteLength").Int())
	if ptr >= size {
		panic(fmt.Sprintf("duckdbwasm: reading %d bytes at %#x is outside the memory of the module", n, ptr))
	}
	n = min(n, size-ptr)
	b := make([]byte, n)
	if n > 0 {
		js.CopyBytesToGo(b, v.Call("subarray", ptr, ptr+n))
	}
	return b
}

// write copies b into the memory of the module.
func (m *machine) write(ptr uint32, b []byte) {
	if len(b) > 0 {
		js.CopyBytesToJS(m.view().Call("subarray", ptr, ptr+uint32(len(b))), b)
	}
}

// close drops the instance. The garbage collector of the browser frees it.
func (m *machine) close(context.Context) error {
	m.mem, m.u8 = js.Undefined(), js.Undefined()
	return nil
}
