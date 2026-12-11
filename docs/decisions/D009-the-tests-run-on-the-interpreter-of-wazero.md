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

- The compiler, until wazero fixes the fault. A small module that shows the
  fault is still to be sent to wazero. `docs/BACKLOG.md` holds it.
