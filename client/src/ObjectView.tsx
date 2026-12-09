// What an object tab shows: data, structure or source. Row data is edited in
// the grid; everything else is changed by writing SQL.
import { type ReactNode, useEffect, useRef, useState } from "react";
import { message } from "./ConnectionDialog";
import { Grid } from "./Grid";
import { useRows } from "./rows";
import { hasRows, refOf, type Tab, type View } from "./state";
import { Dialog, Nothing, plural, Segment } from "./ui";
import type { Api, CommitResult, Page, Review, Row, Source, System } from "./types";

export interface Note {
  text: string;
  bad?: boolean;
}

export interface ViewProps {
  api: Api;
  system: System;
  conn: string;
  tab: Tab;
  patch: (patch: Partial<Tab>) => void;
  query: (sql: string) => void; // opens a query tab
  note: Note;
  say: (note: Note) => void;
  toast: (text: string) => void;
}

const viewNames: Record<View, string> = { data: "Data", structure: "Structure", source: "Source", sql: "SQL" };

function viewsOf(kind: string): View[] {
  if (kind === "Tables") return ["data", "structure"];
  return hasRows(kind) ? ["data", "structure", "source"] : [];
}

function Foot({ tab, patch, note, children, left }: Pick<ViewProps, "tab" | "patch" | "note"> & { children?: ReactNode; left?: ReactNode }) {
  const views = viewsOf(tab.kind);
  return (
    <div className="foot">
      {views.length > 0 && (
        <Segment names={views.map((v) => viewNames[v])} current={viewNames[tab.view]}
          pick={(n) => patch({ view: views.find((v) => viewNames[v] === n)! })} />
      )}
      {left}
      <span className={note.bad ? "message bad" : "message"} role="status">{note.text}</span>
      <span className="sp" />
      {children}
    </div>
  );
}

function QueryButton({ api, conn, tab, query }: ViewProps) {
  return <button className="btn quiet" onClick={() => void api.SelectSQL(refOf(conn, tab)).then(query)}>Query</button>;
}

export function ObjectView(props: ViewProps) {
  if (props.tab.view === "structure") return <Structure {...props} />;
  if (props.tab.view === "source") return <Definition {...props} />;
  return <Data {...props} />;
}

function Data(props: ViewProps) {
  const { api, system, conn, tab, patch, query, note, say, toast } = props;
  const ref = refOf(conn, tab);
  const [version, setVersion] = useState(0);
  const { page, rowAt, need, count, total, seen, counting, loading, error } = useRows(api, ref, { where: tab.where }, version);
  const [menu, setMenu] = useState<{ row: Row; col: number; x: number; y: number; edit: () => void } | null>(null);
  const [refused, setRefused] = useState<CommitResult | null>(null); // the last Commit the server turned down
  const [asking, setAsking] = useState(false); // sure about discarding?
  const [looking, setLooking] = useState<{ row: Row; col: number; text: string; null: boolean } | null>(null);
  const [reviewing, setReviewing] = useState(false);
  const [review, setReview] = useState<Review | null>(null);
  const edited = useRef<{ id: number; col: number }[]>([]); // for ⌘Z
  const reload = () => setVersion((v) => v + 1);
  const failed = (e: unknown) => say({ text: message(e), bad: true });
  const editable = !!page?.editable;
  // A server sends no total with its rows.
  const server = !!page && page.total < 0;

  // The tab shows a dot while it has unsaved changes.
  useEffect(() => {
    if (!page) return;
    if (page.unsaved !== tab.unsaved) patch({ unsaved: page.unsaved });
    if (page.problem && !unreadable(page)) say({ text: page.problem, bad: true });
    if (!page.unsaved) setRefused(null);
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [page]);

  // The review follows what is shown while it is open.
  useEffect(() => {
    if (!reviewing) return;
    let stale = false;
    void api.Review(ref, tab.where).then((r) => { if (!stale) setReview(r); }, (e: unknown) => { if (!stale) say({ text: message(e), bad: true }); });
    return () => { stale = true; };
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [reviewing, page, tab.where]);

  function commit() {
    void api.Commit(ref).then((r) => {
      if (r.failed) return setRefused(r);
      setRefused(null);
      edited.current = [];
      if (r.done) toast(server ? `${plural(r.done, "change")} saved` : `${plural(r.done, "change")} committed to sample data`);
      reload();
    }, failed);
  }

  function discard() {
    setAsking(false);
    edited.current = [];
    setRefused(null);
    void api.Discard(ref).then(reload, failed);
  }

  useEffect(() => {
    const key = (e: KeyboardEvent) => {
      if (!(e.metaKey && e.key === "s")) return;
      e.preventDefault();
      // Leaving the open cell editor saves it first.
      (document.activeElement as HTMLElement | null)?.blur();
      if (editable) commit();
    };
    window.addEventListener("keydown", key);
    return () => window.removeEventListener("keydown", key);
  });

  const copy = (text: string) => void system.copy(text).then(() => say({ text: "Copied." }), failed);
  const copyCell = (row: Row, col: number) => void api.Value(ref, row.id, col).then((v) => copy(v.null ? "NULL" : v.text), failed);
  const edit = (row: Row, col: number, text: string, isNull: boolean) => {
    say({ text: "" });
    void api.Edit(ref, row.id, col, text, isNull).then(() => {
      edited.current.push({ id: row.id, col });
      reload();
    }, failed);
  };
  const revert = (id: number, col: number) => {
    edited.current = edited.current.filter((e) => e.id !== id || e.col !== col); // ⌘Z has nothing to undo there
    void api.Revert(ref, id, col).then(reload, failed);
  };
  const undo = () => {
    const last = edited.current.pop();
    if (last) revert(last.id, last.col);
  };
  const look = (row: Row, col: number) => void api.Value(ref, row.id, col).then((v) => setLooking({ row, col, text: v.text, null: v.null }), failed);
  const filterBy = (row: Row, col: number) => void api.FilterFor(ref, row.id, col).then((where) => { say({ text: "" }); patch({ where }); }, failed);

  let rows = "";
  if (server) {
    if (total !== null) rows = plural(total, "row");
    else if (seen) rows = `${seen}+ rows${counting ? " · counting…" : ""}`;
  } else if (page && !server && page.columns.length) {
    rows = count ? `1–${count} of ${page.total} rows` : `0 of ${page.total} rows`;
  }
  const missing = unreadable(page);
  const clear = () => { say({ text: "" }); patch({ where: "" }); };
  const empty = tab.where ? (
    <Nothing title="No rows">
      <p>No rows match the filter.</p>
      <button className="btn" onClick={clear}>Clear filter</button>
    </Nothing>
  ) : (
    <Nothing title="No rows"><p>{tab.kind === "Tables" ? "This table is empty." : "This view returns no rows."}</p></Nothing>
  );
  const flag = refused && refused.row >= 0 && refused.col >= 0 ? { row: refused.row, col: refused.col } : undefined;
  const unsaved = page?.unsaved ?? 0;
  return (
    <>
      <Filter where={tab.where} clear={clear} hint={hintFor(page?.columns.map((c) => c.name) ?? [])}
        // Applying the same filter again reads again.
        apply={(where) => { say({ text: "" }); if (where === tab.where) reload(); else patch({ where }); }} />
      {refused && (
        <div className="refused" role="alert">
          <strong>Nothing was saved.</strong> <span>{refused.message}</span>
          <span className="sp" />
          <button className="btn quiet" onClick={() => setRefused(null)}>Dismiss</button>
        </div>
      )}
      {missing ? (
        <Nothing title="Couldn’t read the rows">
          <p>{missing}</p>
          <span>
            <button className="btn" onClick={reload}>Try again</button>
          </span>
        </Nothing>
      ) : page ? (
        <Grid numbered columns={page.columns} count={count} rowAt={rowAt} need={need}
          reset={tab.where} empty={empty} flag={flag}
          edit={editable ? { value: (row, col) => api.Value(ref, row.id, col), save: (row, col, text) => edit(row, col, text, false) } : undefined}
          onCopy={copyCell} onView={look} onUndo={editable ? undo : undefined}
          onMenu={(row, col, x, y, start) => setMenu({ row, col, x, y, edit: start })} />
      ) : <div className="gridwrap" />}
      {menu && page && (
        // Deliberately nothing that adds or removes rows.
        <ContextMenu x={menu.x} y={menu.y} close={() => setMenu(null)} items={[
          { label: "Edit cell", off: !editable, run: menu.edit },
          { label: "Set to NULL", off: !editable || !page.columns[menu.col].nullable, run: () => edit(menu.row, menu.col, "", true) },
          { label: "Revert cell", off: !rowAt(menu.row.id)?.cells[menu.col]?.edited, run: () => revert(menu.row.id, menu.col) },
          { label: "View value", run: () => look(menu.row, menu.col) },
          { label: "Filter by this value", run: () => filterBy(menu.row, menu.col) },
          { label: "Copy value", run: () => copyCell(menu.row, menu.col) },
          { label: "Copy row as INSERT", run: () => void api.InsertSQL(ref, menu.row.id).then(copy, failed) },
        ]} />
      )}
      {looking && (
        <Viewer cell={looking} column={page?.columns[looking.col].name ?? ""} editable={editable}
          close={() => setLooking(null)} copy={copy}
          stage={(text) => { setLooking(null); edit(looking.row, looking.col, text, false); }} />
      )}
      {asking && (
        <Dialog small title="Discard changes?" foot={
          <>
            <span className="sp" />
            <button className="btn" autoFocus onClick={() => setAsking(false)}>Cancel</button>
            <button className="btn danger" onClick={discard}>Discard</button>
          </>
        }>
          <p className="note">{plural(unsaved, "unsaved change")} will be thrown away. Nothing has been sent to the database.</p>
        </Dialog>
      )}
      {reviewing && review && (
        <div className="review">
          <div className="rh"><strong>{review.title}</strong><span className="sp" /></div>
          <pre className="sql selectable">{review.sql}</pre>
          <div className="rf">
            <span className="note">{review.note}</span>
            <span className="sp" />
            <button className="btn" onClick={() => copy(review.sql)}>Copy</button>
            <button className="btn" onClick={() => { setReviewing(false); query(review.sql); }}>Open in SQL tab</button>
            <button className="btn quiet" onClick={() => setReviewing(false)}>Close</button>
          </div>
        </div>
      )}
      <Foot tab={tab} patch={patch} note={error ? { text: error, bad: true } : page && !editable && page.readOnly && tab.kind === "Tables" ? { text: `Read-only: ${page.readOnly}.` } : note} left={<QueryButton {...props} />}>
        {!!unsaved && (
          <>
            <span className="pend">{unsaved} unsaved</span>
            <button className="btn quiet" onClick={() => (unsaved >= 2 ? setAsking(true) : discard())}>Discard</button>
            <button className="btn primary" onClick={commit}>Commit<kbd>⌘S</kbd></button>
          </>
        )}
        {loading && <span>Loading…</span>}
        {rows && <span>{rows}</span>}
        <button className="btn" aria-pressed={reviewing} onClick={() => setReviewing(!reviewing)}>Review SQL</button>
      </Foot>
    </>
  );
}

/** Always there: rows are never hidden without it showing. */
/**
 * An example condition made from the table's own columns, so it is never wrong
 * for the table. Names that would need quoting are left out: how to quote them
 * depends on the server.
 */
export function hintFor(names: string[]): string {
  const [a, b] = names.filter((n) => /^[a-z_][a-z0-9_]*$/.test(n));
  if (!a) return "";
  return b ? `${a} = … AND ${b} IS NULL` : `${a} = …`;
}

function Filter({ where, apply, clear, hint }: { where: string; apply: (where: string) => void; clear: () => void; hint: string }) {
  const [text, setText] = useState(where);
  const box = useRef<HTMLInputElement>(null);
  // A filter set from elsewhere, such as "Filter by this value", shows here.
  useEffect(() => setText(where), [where]);
  useEffect(() => {
    const find = (e: KeyboardEvent) => {
      if (!(e.metaKey && e.key === "f")) return;
      e.preventDefault();
      box.current?.focus();
    };
    window.addEventListener("keydown", find);
    return () => window.removeEventListener("keydown", find);
  }, []);
  return (
    <form className="filter" role="search" onSubmit={(e) => { e.preventDefault(); apply(text.trim()); }}>
      <div className="wherebox">
        <label htmlFor="where">WHERE</label>
        <input id="where" ref={box} className="in" spellCheck={false} autoCapitalize="off" autoCorrect="off" placeholder={hint} value={text} onChange={(e) => setText(e.target.value)}
          onKeyDown={(e) => { if (e.key === "Escape") { setText(""); clear(); } }} />
        {(text || where) && <button type="button" className="x" aria-label="Clear WHERE" onClick={() => { setText(""); clear(); }}>×</button>}
      </div>
      <button className="btn">Apply</button>
    </form>
  );
}

/** The whole of one value, for reading, and for changing when the table allows. */
function Viewer({ cell, column, editable, close, copy, stage }: {
  cell: { text: string; null: boolean }; column: string; editable: boolean;
  close: () => void; copy: (text: string) => void; stage: (text: string) => void;
}) {
  const [text, setText] = useState(cell.null ? "" : cell.text);
  return (
    <Dialog title={column} note={cell.null ? "NULL" : undefined} foot={
      <>
        <button className="btn" onClick={() => copy(cell.null ? "NULL" : cell.text)}>Copy</button>
        <span className="sp" />
        <button className="btn" autoFocus onClick={close}>Close</button>
        {editable && <button className="btn primary" disabled={text === (cell.null ? "" : cell.text)} onClick={() => stage(text)}>Stage change</button>}
      </>
    }>
      <textarea className="view" aria-label={`Value of ${column}`} readOnly={!editable} spellCheck={false} value={text} onChange={(e) => setText(e.target.value)} />
    </Dialog>
  );
}

export function ContextMenu({ x, y, items, close }: {
  x: number; y: number; close: () => void; items: { label: string; off?: boolean; run: () => void }[];
}) {
  return (
    <>
      <div className="catch" onMouseDown={close} onContextMenu={(e) => { e.preventDefault(); close(); }} />
      <div className="menu context" role="menu" style={{ left: Math.min(x, window.innerWidth - 220), top: Math.min(y, window.innerHeight - 160) }}>
        {items.map((i) => (
          <button key={i.label} role="menuitem" className="mi" disabled={i.off} onClick={() => { close(); i.run(); }}>{i.label}</button>
        ))}
      </div>
    </>
  );
}

// Why there is nothing to draw at all, as against an empty table.
const unreadable = (page: Page | null) => (page && !page.columns.length ? page.problem : "");

/** A read-only table of text. */
function Plain({ page, system, none }: { page: Page; system: System; none?: string }) {
  if (unreadable(page)) return <Nothing title="Nothing to show"><p>{page.problem}</p></Nothing>;
  return (
    <Grid numbered columns={page.columns} count={page.rows.length} rowAt={(i) => page.rows[i]}
      empty={none ? <Nothing title={none} /> : undefined}
      onCopy={(row, col) => void system.copy(row.cells[col].text)} />
  );
}

function Structure(props: ViewProps) {
  const { api, system, conn, tab, patch, note } = props;
  const [parts, setParts] = useState<string[]>([]);
  const [page, setPage] = useState<{ part: string; page: Page } | null>(null);
  const part = parts.includes(tab.part) ? tab.part : "Columns";

  useEffect(() => void api.Parts(tab.kind).then(setParts), [api, tab.kind]);
  useEffect(() => {
    let stale = false;
    void api.Structure(refOf(conn, tab), part).then((p) => { if (!stale) setPage({ part, page: p }); });
    return () => { stale = true; };
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [api, conn, tab.id, part]);

  return (
    <>
      <div className="subbar">
        <Segment names={parts} current={part} pick={(p) => patch({ part: p })} />
      </div>
      {page ? <Plain key={page.part} page={page.page} system={system} none={`${tab.name} has no ${page.part.toLowerCase()}.`} /> : <div className="gridwrap" />}
      <Foot tab={tab} patch={patch} note={note} left={<QueryButton {...props} />} />
    </>
  );
}

function Definition({ api, system, conn, tab, patch, query, note }: ViewProps) {
  const [source, setSource] = useState<Source | null>(null);
  useEffect(() => {
    let stale = false;
    void api.Source(refOf(conn, tab)).then((s) => { if (!stale) setSource(s); });
    return () => { stale = true; };
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [api, conn, tab.id]);

  return (
    <>
      {!source ? <div className="gridwrap" /> : source.text ? <pre className="src">{source.text}</pre> : <Plain page={source.properties} system={system} />}
      <Foot tab={tab} patch={patch} note={note}>
        {source?.text && <button className="btn" onClick={() => query(source.text)}>Open in SQL tab</button>}
      </Foot>
    </>
  );
}
