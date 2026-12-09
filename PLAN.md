# Rowlark — Plan

A fast, small, keyboard-first desktop database client. More databases will follow the first ones, so engine-specific code stays inside its driver.

## Decisions

| Topic | Decision |
|---|---|
| Language | **Go** (2026-12-03, replacing Rust: the owner knows Go, and the Rust UI toolkit required full Xcode) |
| UI | **Wails v3** with **React and TypeScript** (2026-12-08, replacing Fyne: the owner did not like how it looked, and the approved HTML design ports directly). System web view, no bundled browser. Our own virtualized grid |
| Databases | `pgx` (Postgres), `go-sql-driver/mysql` (MySQL, MariaDB) |
| Platforms | macOS on Apple Silicon first; Windows and Linux later |
| Theme | Dark only |
| Fonts | The system's own for the interface. [JetBrains Mono](https://github.com/JetBrains/JetBrainsMono) for data, built into the app (SIL OFL, `client/public/JetBrainsMono-OFL.txt`) so every platform matches; ligatures off, so data is drawn as stored |
| UI flow | Started from [Tusk](https://github.com/alpcanaydin/tusk), then settled in a design prototype (2026-12-08): home page with recent and all connections, new and edit connection dialogs, connection menu, one tree of database › schema › objects. Our own code and art |
| Changing data | Cells are edited in the grid and staged until Commit. No buttons or menus that add or delete rows, or drop, truncate, rename or alter anything: that is typed in a query tab. Views, functions, sequences and types are view only |
| License | None for now |

## Architecture

`client` → `app.Service` → `db.Driver` → `db.Postgres` / `db.MySQL`. `app` and `db` have no UI toolkit imports; only `main.go` imports Wails. Rows reach the caller in batches through a callback that blocks, so a slow reader slows the server instead of filling memory. The window asks for rows a block at a time and keeps a few blocks.

## Type fidelity

Every cell is a `db.Value`: a kind plus the server's own text. Unknown types keep their text. Edits send text with a server-side cast. Golden tests write every value back and read it again.

Known quirks:
- The MySQL library parses numbers: `YEAR` `0000` is restored to four digits. Floats are reformatted but round-trip exactly. `ZEROFILL` padding is not kept (unverified).
- Text in a `_bin` collation can be reported as binary; valid UTF-8 without control characters is shown as text.
- MySQL's affected-row count is only for the last statement.

## Security

- Passwords only in the macOS Keychain.
- Database content is untrusted and always plain text. In the web view it is only ever rendered as text (never as HTML), and a Content-Security-Policy blocks any script or resource that is not the app's own.
- Wails logs call arguments, passwords included, at debug level. `app.Logger` drops those; never replace it.
- The database enforces permissions; one Confirm | Cancel prompt for destructive statements, no read-only mode.
- Remote connections should default to verified TLS; SSH tunnels must check host keys.

## Status

Done:
- [x] Postgres driver: connect, TLS, URL parsing, streaming, cancel, notices, transaction state, introspection, column origins
- [x] MySQL/MariaDB driver: connect, TLS, streaming, cancel, transaction state
- [x] Saved connections (settings in `connections.json`, passwords in the Keychain through `go-keyring`, which uses `/usr/bin/security`, so other programs run by the same user can ask for them) and the real database tree, read one database at a time
- [x] UI on sample data, following the approved design: home page (edit and delete connections), connection menu and dialog, database › schema › object tree, data/structure/source views, query tabs, staged cell edits, search

Next:
- [x] Browse real tables: the server filters and counts, and the primary key fixes the order so blocks do not overlap (there is no sorting in the UI: users write `ORDER BY` in the SQL tab); the window reads blocks of 200 with LIMIT/OFFSET and cancels the ones it no longer wants. The filter runs as one statement on its own connection. Jumping far into a huge table is as slow as the server's OFFSET
- [x] Run SQL on real servers, as typed, with cancel, errors, notices and transaction state. Each database has one session shared by its query tabs, so one query runs in it at a time. Of several result sets the last is shown. The first 100,000 rows (or about 100 MB) are held; the rest are read and dropped, because stopping early would undo something like `DELETE … RETURNING`
- [x] Connect the rest to the drivers: commit edits by primary key, structure and source (Postgres and MySQL/MariaDB)
- [x] MySQL: notices. `SHOW WARNINGS` is read after the statement, with the affected count taken first through `GET DIAGNOSTICS`, since reading the count erases the warnings. Only the last statement of several is remembered by the server
- [ ] MySQL: column origins, `mysql://` URLs
- [ ] Postgres: request TCP keepalive on the server
- [ ] Re-test against the Rust version's edge cases (not all were ported; see Git history before 2026-12-03)
- [ ] Export, straight from the driver to the file
- [ ] Measure grid scrolling and memory with large results. Measured 2026-12-09 (M1, 48k rows): scrolling used up to 400 MB at a normal speed and 1.2 GB when flung, all graphics buffers freed within seconds; a layer for the grid's table brought that to about 210 MB and 600 MB. Even a blank tall page costs 800 MB when flung, so the rest is WebKit's. Large query results are not measured
- [ ] SQL highlighting, history, saved queries, autocomplete
- [ ] SSH tunnels, signing and notarization
