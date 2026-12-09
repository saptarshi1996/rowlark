// Package db talks to the databases Rowlark supports: PostgreSQL and
// MySQL/MariaDB so far, with more to come. It has no UI dependencies.
//
// Values are kept as the exact text the server sent. Nothing is converted
// through float64 or reformatted.
package db

import (
	"context"
	"errors"
)

// Kind says how to show a value. The data itself stays text.
type Kind int

const (
	Null Kind = iota
	Bool
	Int
	Float
	Decimal
	Text
	Bytes // Text holds the raw bytes
	JSON
	Timestamp
	Date
	Time
	UUID
	Array
	Unknown // a type we do not map: the server's text is still shown
)

// Value is one cell.
type Value struct {
	Kind  Kind
	Text  string
	Items []Value // only for Array
}

type Origin struct{ Schema, Table, Column string }

type Column struct {
	Name, Type string
	Numeric    bool    // set by ReadRows
	Origin     *Origin // nil unless it is a plain table column (Postgres only)
}

type Notice struct{ Severity, Message string }

// Event is one message from a running query. Exactly one field is set.
// For each result set: Columns first, then batches of Rows.
type Event struct {
	Columns []Column
	Rows    [][]Value
	Notice  *Notice
}

// Emit receives events. The query waits while it runs (so a slow reader slows
// the server down instead of filling memory). Returning an error stops the query.
type Emit func(Event) error

type Summary struct{ Returned, Affected int64 }

type TxState int

const (
	TxIdle TxState = iota
	TxOpen
	TxAborted
	TxBusy
)

// BatchSize is how many rows are handed over at a time.
const BatchSize = 1000

// ErrCancelled means the query was stopped on request; it is not a failure.
var ErrCancelled = errors.New("query cancelled")

var errClosed = errors.New("the connection is closed")

// ServerError is the server's own answer, unchanged.
type ServerError struct{ Code, Message string }

func (e *ServerError) Error() string { return e.Message }

// Session is where the user's SQL runs. Settings, temporary tables and open
// transactions stay in it from one run to the next.
type Session interface {
	// Run sends sql exactly as given and streams the results. Cancelling ctx
	// stops it on the server.
	Run(ctx context.Context, sql string, emit Emit) (Summary, error)
	TransactionState(ctx context.Context) (TxState, error)
}

// Driver is one connection. The UI talks only to this. Its own Session is in
// the database connected to.
type Driver interface {
	Session
	// In is the session for one database, opened the first time it is asked
	// for; "" is the one connected to.
	In(ctx context.Context, database string) (Session, error)
	// Ping checks the connection and returns the server's version text.
	Ping(ctx context.Context) (string, error)
	// Cancel stops the running query on the server. Does nothing when idle.
	Cancel(ctx context.Context) error
	// Databases lists the databases this user can look into.
	Databases(ctx context.Context) ([]string, error)
	// Browse lists what a database holds, by schema; "" is the one connected to.
	Browse(ctx context.Context, database string) ([]Schema, error)
	// ReadRows and CountRows look into one table. Cancelling ctx stops them.
	ReadRows(ctx context.Context, q TableQuery) (Block, error)
	CountRows(ctx context.Context, q TableQuery) (int64, error)
	// ApplyEdits changes cells in one transaction: all of them, or none.
	ApplyEdits(ctx context.Context, q EditQuery) error
	// ReadSQL and EditSQL are the statements ReadRows and ApplyEdits send, with
	// the values written in, for the user to look at.
	ReadSQL(ctx context.Context, q TableQuery) (string, error)
	EditSQL(ctx context.Context, q EditQuery) ([]string, error)
	// Structure is one section of an object's Structure screen, and Definition
	// is what a view, function, sequence or type is made of.
	Structure(ctx context.Context, o ObjectRef, part string) (Section, error)
	Definition(ctx context.Context, o ObjectRef) (Definition, error)
	Close() error
}

// batcher collects rows and passes them on in groups.
type batcher struct {
	emit Emit
	rows [][]Value
}

func (b *batcher) add(row []Value) error {
	b.rows = append(b.rows, row)
	if len(b.rows) < BatchSize {
		return nil
	}
	return b.flush()
}

func (b *batcher) flush() error {
	if len(b.rows) == 0 {
		return nil
	}
	rows := b.rows
	b.rows = nil
	return b.emit(Event{Rows: rows})
}
