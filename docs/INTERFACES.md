# Interfaces

This is every interface of `database/sql/driver` that the driver implements.
The assertions at the top of each file hold the list.

| Type | Interfaces |
| --- | --- |
| `Driver` | `driver.Driver`, `driver.DriverContext` |
| `Connector` | `driver.Connector`, `io.Closer` |
| `Conn` | `driver.Conn`, `driver.ConnBeginTx`, `driver.ConnPrepareContext`, `driver.ExecerContext`, `driver.QueryerContext`, `driver.Pinger`, `driver.Validator`, `driver.NamedValueChecker` |
| `Stmt` | `driver.Stmt`, `driver.StmtExecContext`, `driver.StmtQueryContext` |
| `Rows` | `driver.Rows`, `driver.RowsColumnTypeDatabaseTypeName`, `driver.RowsColumnTypeScanType`, `driver.RowsColumnTypeNullable` |

`Conn` also has methods that a caller reaches through `sql.Conn.Raw`:
`AutoCommit`, which `usql` reads for its prompt, and `Version`.

`SetLoader` and `SetSaver` connect a database to a file (D12). `SetModuleURL`
sets the URL that a browser build fetches the module from (D13).

`*Error` has `AuthenticationRefused` and `ErrVerbose`, which `usql` asks every
error for.

`Result.LastInsertId` returns `ErrLastInsertID`, because DuckDB returns no row
id for an INSERT. A transaction can be read only. Its isolation level can be
the default or `sql.LevelSnapshot`, which is the one level of DuckDB.

## Values

| DuckDB | Go |
| --- | --- |
| BOOLEAN | `bool` |
| TINYINT, SMALLINT, INTEGER, BIGINT | `int64` |
| UTINYINT, USMALLINT, UINTEGER, UBIGINT | `uint64` |
| FLOAT, DOUBLE | `float64` |
| VARCHAR | `string` |
| BLOB | `[]byte` |
| TIMESTAMP and its variants, TIMESTAMPTZ | `time.Time` in UTC, to the microsecond |
| DATE | `time.Time` at midnight UTC |
| every other type, and an infinite date or timestamp | `string`, in the form that DuckDB prints |
| NULL | `nil`, and never a zero value |

The other types include DECIMAL, HUGEINT, UUID, INTERVAL, TIME, JSON, LIST,
STRUCT and MAP. `ColumnTypeDatabaseTypeName` gives the name of the type as
DuckDB writes it, such as `DECIMAL(10,2)`.

An argument can be `nil`, `bool`, `int64`, `uint64`, `float64`, `string`,
`[]byte` or `time.Time`, and `database/sql` converts the other numeric types to
these. A `time.Time` binds as a TIMESTAMP in UTC, and a nil `[]byte` as NULL.
DuckDB casts a `string` to the type of the parameter, so a DECIMAL or a UUID
binds as text.
