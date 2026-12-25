// index.html starts this Worker, which runs the Go program that the query
// names. It sends each line that the program prints, and then the exit code.
importScripts("wasm_exec.js");
console.log = (...args) => postMessage({ line: args.join(" ") });
(async () => {
  let code = 0;
  try {
    const go = new Go();
    const params = new URLSearchParams(location.search);
    go.argv = ["test.wasm", ...(JSON.parse(params.get("args")) || [])];
    go.exit = (c) => {
      code = c;
    };
    const src = await WebAssembly.instantiateStreaming(fetch(params.get("wasm")), go.importObject);
    await go.run(src.instance);
  } catch (e) {
    postMessage({ line: String(e) });
    code = code || 1;
  }
  postMessage({ code });
})();
