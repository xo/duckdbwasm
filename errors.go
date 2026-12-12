package duckdbwasm

import (
	"context"
	"strconv"
	"strings"
	"time"
)

// Error is an error that DuckDB returned. A caller finds the kind with
// errors.As, or tests it with errors.Is and a Kind:
//
//	if errors.Is(err, duckdbwasm.ErrConstraint) { ... }
type Error struct {
	// Kind is the kind of the error, such as ErrParser.
	Kind Kind
	// Message is the text that DuckDB gave, without the name of the kind in
	// front.
	Message string
}

// Error implements error.
func (e *Error) Error() string {
	return "duckdbwasm: " + e.Kind.Name() + " Error: " + e.Message
}

// Is reports whether target is the kind of e.
func (e *Error) Is(target error) bool {
	k, ok := target.(Kind)
	return ok && k == e.Kind
}

// AuthenticationRefused is false. DuckDB in memory has no credential to
// refuse. A client such as usql asks every error for this method.
func (*Error) AuthenticationRefused() bool { return false }

// ErrVerbose returns the error in the form of the verbose mode of libpq,
// which psql shows for \errverbose, so that the output is the same for every
// database. usql finds the method with errors.As. The argument is not used.
func (e *Error) ErrVerbose(string) string {
	return "ERROR:  " + e.Kind.Name() + ": " + e.Message
}

// Kind is the kind of an error of DuckDB, which is its ExceptionType. It is
// also an error, so that errors.Is can compare an Error with it.
type Kind int

// The kinds, with the values of ExceptionType in DuckDB.
const (
	ErrInvalid              Kind = 0
	ErrOutOfRange           Kind = 1
	ErrConversion           Kind = 2
	ErrUnknownType          Kind = 3
	ErrDecimal              Kind = 4
	ErrMismatchType         Kind = 5
	ErrDivideByZero         Kind = 6
	ErrObjectSize           Kind = 7
	ErrInvalidType          Kind = 8
	ErrSerialization        Kind = 9
	ErrTransaction          Kind = 10
	ErrNotImplemented       Kind = 11
	ErrExpression           Kind = 12
	ErrCatalog              Kind = 13
	ErrParser               Kind = 14
	ErrPlanner              Kind = 15
	ErrScheduler            Kind = 16
	ErrExecutor             Kind = 17
	ErrConstraint           Kind = 18
	ErrIndex                Kind = 19
	ErrStat                 Kind = 20
	ErrConnection           Kind = 21
	ErrSyntax               Kind = 22
	ErrSettings             Kind = 23
	ErrBinder               Kind = 24
	ErrNetwork              Kind = 25
	ErrOptimizer            Kind = 26
	ErrNullPointer          Kind = 27
	ErrIO                   Kind = 28
	ErrInterrupt            Kind = 29
	ErrFatal                Kind = 30
	ErrInternal             Kind = 31
	ErrInvalidInput         Kind = 32
	ErrOutOfMemory          Kind = 33
	ErrPermission           Kind = 34
	ErrParameterNotResolved Kind = 35
	ErrParameterNotAllowed  Kind = 36
	ErrDependency           Kind = 37
	ErrHTTP                 Kind = 38
	ErrMissingExtension     Kind = 39
	ErrAutoload             Kind = 40
	ErrSequence             Kind = 41
	ErrInvalidConfiguration Kind = 42
	ErrDataCorruption       Kind = 43
	ErrResourceInUse        Kind = 44
)

// kindNames are the names that DuckDB puts in front of a message, as in
// "Parser Error: ...". They come from EXCEPTION_MAP in
// src/common/exception.cpp.
var kindNames = map[Kind]string{
	ErrInvalid: "Invalid", ErrOutOfRange: "Out of Range", ErrConversion: "Conversion",
	ErrUnknownType: "Unknown Type", ErrDecimal: "Decimal", ErrMismatchType: "Mismatch Type",
	ErrDivideByZero: "Divide by Zero", ErrObjectSize: "Object Size", ErrInvalidType: "Invalid type",
	ErrSerialization: "Serialization", ErrTransaction: "TransactionContext",
	ErrNotImplemented: "Not implemented", ErrExpression: "Expression", ErrCatalog: "Catalog",
	ErrParser: "Parser", ErrPlanner: "Planner", ErrScheduler: "Scheduler", ErrExecutor: "Executor",
	ErrConstraint: "Constraint", ErrIndex: "Index", ErrStat: "Stat", ErrConnection: "Connection",
	ErrSyntax: "Syntax", ErrSettings: "Settings", ErrBinder: "Binder", ErrNetwork: "Network",
	ErrOptimizer: "Optimizer", ErrNullPointer: "NullPointer", ErrIO: "IO", ErrInterrupt: "INTERRUPT",
	ErrFatal: "FATAL", ErrInternal: "INTERNAL", ErrInvalidInput: "Invalid Input",
	ErrOutOfMemory: "Out of Memory", ErrPermission: "Permission",
	ErrParameterNotResolved: "Parameter Not Resolved", ErrParameterNotAllowed: "Parameter Not Allowed",
	ErrDependency: "Dependency", ErrHTTP: "HTTP", ErrMissingExtension: "Missing Extension",
	ErrAutoload: "Extension Autoloading", ErrSequence: "Sequence",
	ErrInvalidConfiguration: "Invalid Configuration", ErrDataCorruption: "Data Corruption",
	ErrResourceInUse: "Resource In Use",
}

// Name returns the name of the kind, such as Parser.
func (k Kind) Name() string {
	if n, ok := kindNames[k]; ok {
		return n
	}
	return "Kind " + strconv.Itoa(int(k))
}

// Error implements error.
func (k Kind) Error() string {
	return "duckdbwasm: " + k.Name() + " Error"
}

// parseError makes an Error from a message of DuckDB. The C API gives only
// the text, so the kind comes from the name in front of it. A message with no
// known name is ErrInvalid, with the whole text.
func parseError(msg string) *Error {
	if name, rest, ok := strings.Cut(msg, " Error: "); ok {
		for k, n := range kindNames {
			if n == name {
				return &Error{Kind: k, Message: rest}
			}
		}
	}
	return &Error{Kind: ErrInvalid, Message: msg}
}

// DriverError is an error of the driver and not of DuckDB.
type DriverError string

// Error implements error.
func (e DriverError) Error() string {
	return string(e)
}

// The errors of the driver.
const (
	// ErrClosed is the error of a call on a closed connector, connection,
	// statement or result set.
	ErrClosed DriverError = "duckdbwasm: using a closed object"
	// ErrModule is the error of a module that does not hold what the driver
	// needs, or that trapped.
	ErrModule DriverError = "duckdbwasm: running the module"
	// ErrFetch is the error of a browser build that cannot fetch the module
	// from the URL that SetModuleURL sets.
	ErrFetch DriverError = "duckdbwasm: fetching the module"
	// ErrChecksum is the error of a module that is not the one this release
	// of the package was built with.
	ErrChecksum DriverError = "duckdbwasm: the module does not match its SHA-256"
	// ErrNamed is the error of a named argument, which the driver does not
	// take yet.
	ErrNamed DriverError = "duckdbwasm: binding a named argument is not supported"
	// ErrRepeatedKey is the error of a key that is in a data source name
	// more than once.
	ErrRepeatedKey DriverError = "duckdbwasm: a key of the data source name repeats"
	// ErrArguments is the error of a count of arguments that does not match
	// the parameters of the statement.
	ErrArguments DriverError = "duckdbwasm: wrong number of arguments"
	// ErrArgumentType is the error of an argument of a type that the driver
	// cannot bind.
	ErrArgumentType DriverError = "duckdbwasm: unsupported argument type"
	// ErrLastInsertID is the error of Result.LastInsertId. DuckDB returns no
	// row id for an INSERT. Use INSERT ... RETURNING instead.
	ErrLastInsertID DriverError = "duckdbwasm: LastInsertId is not supported, use RETURNING"
	// ErrIsolation is the error of an isolation level other than the default
	// or snapshot, which is the only level DuckDB has.
	ErrIsolation DriverError = "duckdbwasm: setting an isolation level other than snapshot is not supported"
)

// lastError reads the error of the last call of the module. mod.mu must be
// held.
func (mod *module) lastError(ctx context.Context) error {
	ptr, err := mod.call(ctx, fnErrmsg)
	if err != nil {
		return err
	}
	return parseError(mod.cstring(ptr))
}

// stopped returns the error of ctx, if it is done or its deadline passed.
// The module reads the wall clock itself, so it can stop a statement before
// the timer of the context fires, which reads the monotonic clock. A browser
// lets the two drift apart. So this compares the wall clock in milliseconds,
// as the module does.
func stopped(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if ms := deadlineMillis(ctx); ms != 0 && time.Now().UnixMilli() >= ms {
		return context.DeadlineExceeded
	}
	return nil
}

// deadlineMillis returns the deadline of ctx as milliseconds since the Unix
// epoch, rounded up, so that the module never stops a statement before the
// deadline. It is 0 if ctx has no deadline.
func deadlineMillis(ctx context.Context) int64 {
	d, ok := ctx.Deadline()
	if !ok {
		return 0
	}
	return max((d.UnixNano()+999_999)/1_000_000, 1)
}
