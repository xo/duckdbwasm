package duckdbwasm

import (
	"database/sql/driver"
	"encoding/binary"
	"fmt"
	"math"
	"reflect"
	"time"
)

// The type bytes of the encoding that xo.cpp uses for the arguments of a
// statement and for the rows of a result. xo.cpp has the same list.
const (
	typeNull      = 0
	typeBool      = 1
	typeInt       = 2
	typeUint      = 3
	typeFloat     = 4
	typeText      = 5
	typeBlob      = 6
	typeTimestamp = 7
	typeDate      = 8
)

// checkValue takes the types that encodeArgs binds as they are.
func checkValue(nv *driver.NamedValue) error {
	switch nv.Value.(type) {
	case nil, int64, uint64, float64, bool, string, []byte, time.Time:
		return nil
	}
	return driver.ErrSkip
}

// encodeArgs encodes the arguments of a statement for xo_bind. A time.Time
// is a TIMESTAMP in microseconds in UTC, and a nil []byte is NULL.
func encodeArgs(args []driver.NamedValue) ([]byte, error) {
	var b []byte
	for _, a := range args {
		if a.Name != "" {
			return nil, ErrNamed
		}
		switch v := a.Value.(type) {
		case nil:
			b = append(b, typeNull)
		case bool:
			var n byte
			if v {
				n = 1
			}
			b = append(b, typeBool, n)
		case int64:
			b = append(b, typeInt)
			b = binary.LittleEndian.AppendUint64(b, uint64(v))
		case uint64:
			b = append(b, typeUint)
			b = binary.LittleEndian.AppendUint64(b, v)
		case float64:
			b = append(b, typeFloat)
			b = binary.LittleEndian.AppendUint64(b, math.Float64bits(v))
		case string:
			b = appendBytes(b, typeText, []byte(v))
		case []byte:
			if v == nil {
				b = append(b, typeNull)
				break
			}
			b = appendBytes(b, typeBlob, v)
		case time.Time:
			b = append(b, typeTimestamp)
			b = binary.LittleEndian.AppendUint64(b, uint64(v.UnixMicro()))
		default:
			return nil, fmt.Errorf("binding argument %d of type %T: %w", a.Ordinal, v, ErrArgumentType)
		}
	}
	return b, nil
}

// appendBytes appends a type byte, a length and the bytes.
func appendBytes(b []byte, typ byte, v []byte) []byte {
	b = append(b, typ)
	b = binary.LittleEndian.AppendUint32(b, uint32(len(v)))
	return append(b, v...)
}

// column is a column of a result.
type column struct {
	name string
	// typ is the type as DuckDB names it, such as DECIMAL(18,3).
	typ string
	// kind is the type byte of the values of the column that are not
	// NULL.
	kind byte
}

// scanType returns the Go type of a value that is not NULL.
func (c column) scanType() reflect.Type {
	switch c.kind {
	case typeBool:
		return reflect.TypeFor[bool]()
	case typeInt:
		return reflect.TypeFor[int64]()
	case typeUint:
		return reflect.TypeFor[uint64]()
	case typeFloat:
		return reflect.TypeFor[float64]()
	case typeText:
		return reflect.TypeFor[string]()
	case typeBlob:
		return reflect.TypeFor[[]byte]()
	case typeTimestamp, typeDate:
		return reflect.TypeFor[time.Time]()
	}
	return reflect.TypeFor[any]()
}

// decodeColumns decodes the buffer of xo_columns: the count of columns, and
// for each its name, its type and its type byte.
func decodeColumns(b []byte) ([]column, error) {
	if len(b) < 4 {
		return nil, fmt.Errorf("reading the count of columns: %w", ErrModule)
	}
	n := binary.LittleEndian.Uint32(b)
	b = b[4:]
	cols := make([]column, 0, n)
	for i := range n {
		var c column
		var ok bool
		if c.name, b, ok = readBytes(b); !ok {
			return nil, fmt.Errorf("reading the name of column %d: %w", i, ErrModule)
		}
		if c.typ, b, ok = readBytes(b); !ok || len(b) < 1 {
			return nil, fmt.Errorf("reading the type of column %d: %w", i, ErrModule)
		}
		c.kind, b = b[0], b[1:]
		cols = append(cols, c)
	}
	return cols, nil
}

// readBytes reads a length of four bytes and the bytes, as a string.
func readBytes(b []byte) (string, []byte, bool) {
	if len(b) < 4 {
		return "", nil, false
	}
	n := binary.LittleEndian.Uint32(b)
	b = b[4:]
	if uint64(len(b)) < uint64(n) {
		return "", nil, false
	}
	return string(b[:n]), b[n:], true
}

// errShort is the error of a row that ends before its last value.
func errShort(i int) error {
	return fmt.Errorf("reading column %d: the row is short: %w", i, ErrModule)
}

// decodeRow decodes one row of the buffer of xo_fetch into dest, and returns
// the rest of the buffer. A NULL is nil, never a zero value.
func decodeRow(b []byte, cols []column, dest []driver.Value) ([]byte, error) {
	for i := range cols {
		if len(b) == 0 {
			return nil, errShort(i)
		}
		typ := b[0]
		b = b[1:]
		var v driver.Value
		switch typ {
		case typeNull:
		case typeBool:
			if len(b) < 1 {
				return nil, errShort(i)
			}
			v, b = b[0] != 0, b[1:]
		case typeInt, typeUint, typeFloat, typeTimestamp, typeDate:
			if len(b) < 8 {
				return nil, errShort(i)
			}
			u := binary.LittleEndian.Uint64(b)
			b = b[8:]
			v = fixed(typ, u)
		case typeText, typeBlob:
			if len(b) < 4 {
				return nil, errShort(i)
			}
			n := binary.LittleEndian.Uint32(b)
			b = b[4:]
			if uint64(len(b)) < uint64(n) {
				return nil, errShort(i)
			}
			if typ == typeText {
				v = string(b[:n])
			} else {
				v = append([]byte(nil), b[:n]...)
			}
			b = b[n:]
		default:
			return nil, fmt.Errorf("reading column %d: the type byte %d: %w", i, typ, ErrModule)
		}
		if i < len(dest) {
			dest[i] = v
		}
	}
	return b, nil
}

// fixed returns the value of a type that has eight bytes.
func fixed(typ byte, u uint64) driver.Value {
	switch typ {
	case typeInt:
		return int64(u)
	case typeUint:
		return u
	case typeFloat:
		return math.Float64frombits(u)
	case typeTimestamp:
		return time.UnixMicro(int64(u)).UTC()
	default:
		return time.Unix(int64(u)*86400, 0).UTC()
	}
}
