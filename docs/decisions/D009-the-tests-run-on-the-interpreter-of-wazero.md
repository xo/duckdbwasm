# D9. The tests run on the interpreter of wazero

Status: Proposed.

`machine_wazero.go` runs the module with the interpreter of wazero, with the
exception instructions on (`experimental.CoreFeaturesExceptionHandling`). It
does not use the compiler of wazero.

## Reason

The compiler of wazero v1.12.0 runs the exceptions of DuckDB wrong. In the
prototype, a query that throws and catches an exception in the binder of
DuckDB freed a bad pointer, and the module trapped. The interpreter ran the
same module correctly, and so did Node.

The interpreter also starts sooner. It made the 37 MB module ready in 0.9 s.
The compiler took 9 s. The wazero build is for tests only (D1), so the speed
of a query matters less than the start.

## Rejected

- The compiler, until a release of wazero has the fix. The fault is
  wazero/wazero#2503, which another user of DuckDB reported, and
  wazero/wazero#2504 fixed it on 2026-06-24, after v1.12.0.

## What a test of the fix showed

On 2026-12-25, the tests ran on the compiler. With v1.12.0,
`TestErrorCarriesTheKind` and `TestSQLiteFileOpensReadOnly` failed with traps.
With the commit 403749ff of wazero, both passed.

The compiler is still slower for these tests. The interpreter runs the whole
suite in 22 seconds. With the compiler, each of the two tests takes about two
minutes alone. To compile the module takes about 80 seconds of that. The copy of
the stack at each `try_table` takes about 30 seconds, and wazero/wazero#2573
describes that copy. wazero/wazero#2522 is open too. It is a use of freed memory
when a module keeps an exception.
