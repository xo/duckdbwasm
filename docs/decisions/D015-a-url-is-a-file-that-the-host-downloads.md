# D15. A URL is a file that the host downloads

Status: Proposed. Amends D3 and D10.

`read_csv`, `read_json`, `read_parquet` and every other function that reads a
file accept a URL that starts with `http://` or `https://`. `xo.cpp` registers
a file system, `webfs`, for these two prefixes, in every database. It only
reads. It asks the host for the whole file with one import, `xo_http_get`, and
copies the body into the module with another, `xo_http_body`.

In a browser, the host sends a synchronous `XMLHttpRequest`. In a Worker, the
request gives the bytes and stops at the deadline of the statement. The main
thread of a page refuses both for a synchronous request. There, the host reads
the body as text in the character set `x-user-defined`, which keeps every
byte, and a deadline does not stop the download. On wazero, the host uses
`net/http`.

DuckDB opens a file more than once in a statement, first to find the format
and then to read the rows. `webfs` keeps each body until the statement ends,
so a statement downloads a file once. Nothing is kept for the next statement,
because the host does not say whether a file changed.

A URL is one file. Its `?`, `*` and `[` are not a pattern. An answer with a
status that is not 2xx is an error of the kind `ErrHTTP` that holds the
status. A request with no answer is one too. A browser does not tell a program
why a request failed, so that error names both causes: the server did not
answer, or it does not allow requests from a web page (CORS).

The configuration option `force_download` of the extension `httpfs` exists and
does nothing. `enable_external_access=false` refuses a URL, as it refuses a
file.

## Reason

The maintainers of `usql` asked for it, for a demo on `usql-site` that reads
public data. DuckDB reads a URL with the extension `httpfs`, and this build
loads no extension at run time (D3).

DuckDB calls a file system and waits for the result. No promise can settle
while the module runs, so `fetch` cannot work, and a synchronous request is
the only one that can.

## What it amends

D3 built the module with no HTTP client. It still holds none, and the host now
sends requests for it. D10 gave the module no files. A URL is now a file that
the module can read.

## Rejected

- The extension `httpfs`. It needs sockets and OpenSSL, and a browser has no
  sockets.
- A download of only the parts that DuckDB reads, with the header `Range`. It
  makes a large Parquet file faster. But a browser asks the server first
  whether it allows some of these requests, and many servers do not. The
  backlog holds it.
- An error on the main thread of a page. The request works there, and it
  blocks the page only as every statement does.
- A build of the module that can wait for a promise, with the stack switching
  of JavaScript. Not every current browser has it.
