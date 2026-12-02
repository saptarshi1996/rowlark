# Rowlark — Plan

A fast, small, keyboard-first desktop client for PostgreSQL and MySQL/MariaDB.

## Decisions

| Topic | Decision |
|---|---|
| Language | **Go** (2026-12-03, replacing Rust: the owner knows Go, and the Rust UI toolkit required full Xcode) |
| UI | **Fyne**, with our own virtualized grid. No webview, no JavaScript |
| Databases | `pgx` (Postgres), `go-sql-driver/mysql` (MySQL, MariaDB) |
| Platforms | macOS on Apple Silicon first; Windows and Linux later |
| Theme | Dark only |
| License | None for now |

## Architecture

`ui` → `db.Driver` → `db.Postgres` / `db.MySQL`. `db` has no UI imports. Rows reach the caller in batches through a callback that blocks, so a slow reader slows the server instead of filling memory. The UI must run queries off the UI goroutine.

## Type fidelity

Every cell is a `db.Value`: a kind plus the server's own text. Unknown types keep their text. Edits send text with a server-side cast. Golden tests write every value back and read it again.

Known quirks:
- The MySQL library parses numbers: `YEAR` `0000` is restored to four digits. Floats are reformatted but round-trip exactly. `ZEROFILL` padding is not kept (unverified).
- Text in a `_bin` collation can be reported as binary; valid UTF-8 without control characters is shown as text.
- MySQL's affected-row count is only for the last statement.

## Security

- Passwords only in the macOS Keychain.
- Database content is untrusted and always plain text.
- The database enforces permissions; one Confirm | Cancel prompt for destructive statements, no read-only mode.
- Remote connections should default to verified TLS; SSH tunnels must check host keys.

## Status

Done:
- [x] Postgres driver: connect, TLS, URL parsing, streaming, cancel, notices, transaction state, introspection, column origins
- [x] MySQL/MariaDB driver: connect, TLS, streaming, cancel, transaction state
- [x] UI on sample data: sidebar, tabs, grid, staged edits, review SQL, dialogs, quick open

Next:
- [ ] Connect the UI to the drivers; save connections; passwords in the Keychain
- [ ] MySQL: introspection, notices (warnings), column origins, `mysql://` URLs
- [ ] Postgres: request TCP keepalive on the server
- [ ] Re-test against the Rust version's edge cases (not all were ported; see Git history before 2026-12-03)
- [ ] Bounded row window for large results; export
- [ ] Measure grid scrolling and memory with large results
- [ ] SQL highlighting, history, saved queries, autocomplete
- [ ] SSH tunnels, signing and notarization
