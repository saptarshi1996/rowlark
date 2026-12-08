// What an object tab shows: data, structure or source. Row data is edited in
// the grid; everything else is changed by writing SQL.
import { type ReactNode, useEffect, useState } from "react";
import { message } from "./ConnectionDialog";
import { Grid } from "./Grid";
import { useRows } from "./rows";
import { hasRows, refOf, type Tab, type View } from "./state";
import type { Api, Page, Row, Source, System } from "./types";
import { Icon, Nothing, plural, Segment } from "./ui";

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
  const { api, system, conn, tab, patch, note, say, toast } = props;
  const ref = refOf(conn, tab);
  const [version, setVersion] = useState(0);
  const { page, rowAt, need, count, total, seen, counting, loading, error } = useRows(api, ref, { where: tab.where, sort: tab.sort, desc: tab.desc }, version);
  const [menu, setMenu] = useState<{ row: Row; col: number; x: number; y: number; edit: () => void } | null>(null);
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
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [page]);

  function commit() {
    void api.Commit(ref).then((n) => {
      if (n) toast(`${plural(n, "change")} committed to sample data`);
      reload();
    }, failed);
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
    void api.Edit(ref, row.id, col, text, isNull).then(reload, failed);
  };

  function sort(col: number) {
    // Click cycles ascending, descending, unsorted.
    if (tab.sort !== col) patch({ sort: col, desc: false });
    else if (!tab.desc) patch({ desc: true });
    else patch({ sort: -1, desc: false });
  }

  let rows = "";
  if (server) {
    if (total !== null) rows = plural(total, "row");
    else if (seen) rows = `${seen}+ rows${counting ? " · counting…" : ""}`;
  } else if (page && !server && page.columns.length) {
    rows = count ? `1–${count} of ${page.total} rows` : `0 of ${page.total} rows`;
  }
  const missing = unreadable(page);
  // Hiding the bar also clears the filter, so rows are never hidden unseen.
  const filter = (filtering: boolean) => { say({ text: "" }); patch({ filtering, where: "" }); };
  const empty = tab.where ? (
    <Nothing title="No rows">
      <p>No rows match the filter.</p>
      <button className="btn" onClick={() => filter(false)}>Clear filter</button>
    </Nothing>
  ) : (
    <Nothing title="No rows"><p>{tab.kind === "Tables" ? "This table is empty." : "This view returns no rows."}</p></Nothing>
  );
  return (
    <>
      {tab.filtering && (
        // Applying the same filter again reads again.
        <Filter where={tab.where} apply={(where) => { say({ text: "" }); if (where === tab.where) reload(); else patch({ where }); }} />
      )}
      {missing ? (
        <Nothing title="Couldn’t read the rows">
          <p>{missing}</p>
          <span>
            <button className="btn" onClick={reload}>Try again</button>
            {tab.sort >= 0 && <button className="btn" onClick={() => patch({ sort: -1, desc: false })}>Remove sort</button>}
          </span>
        </Nothing>
      ) : page ? (
        <Grid numbered columns={page.columns} count={count} rowAt={rowAt} need={need}
          reset={JSON.stringify([tab.where, tab.sort, tab.desc])} empty={empty}
          sort={{ col: tab.sort, desc: tab.desc }} onSort={sort}
          edit={editable ? { value: (row, col) => api.Value(ref, row.id, col), save: (row, col, text) => edit(row, col, text, false) } : undefined}
          onCopy={copyCell}
          onMenu={(row, col, x, y, start) => setMenu({ row, col, x, y, edit: start })} />
      ) : <div className="gridwrap" />}
      {menu && page && (
        // Deliberately nothing that adds or removes rows.
        <ContextMenu x={menu.x} y={menu.y} close={() => setMenu(null)} items={[
          { label: "Edit cell", off: !editable, run: menu.edit },
          { label: "Set to NULL", off: !editable || !page.columns[menu.col].nullable, run: () => edit(menu.row, menu.col, "", true) },
          { label: "Copy value", run: () => copyCell(menu.row, menu.col) },
          { label: "Copy row as INSERT", run: () => void api.InsertSQL(ref, menu.row.id).then(copy, failed) },
        ]} />
      )}
      <Foot tab={tab} patch={patch} note={error ? { text: error, bad: true } : note} left={<QueryButton {...props} />}>
        {!!page?.unsaved && (
          <>
            <span className="pend">{page.unsaved} unsaved</span>
            <button className="btn quiet" onClick={() => void api.Discard(ref).then(reload, failed)}>Discard</button>
            <button className="btn primary" onClick={commit}>Commit<kbd>⌘S</kbd></button>
          </>
        )}
        {loading && <span>Loading…</span>}
        {rows && <span>{rows}</span>}
        <button className="btn" aria-pressed={tab.filtering} onClick={() => filter(!tab.filtering)}>
          <Icon name="filter" />Filter
        </button>
      </Foot>
    </>
  );
}

function Filter({ where, apply }: { where: string; apply: (where: string) => void }) {
  const [text, setText] = useState(where);
  return (
    <form className="filter" onSubmit={(e) => { e.preventDefault(); apply(text); }}>
      <label htmlFor="where">WHERE</label>
      <input id="where" className="in" autoFocus spellCheck={false} autoCapitalize="off" autoCorrect="off"
        placeholder="plan <> 'free' AND balance > 100" value={text} onChange={(e) => setText(e.target.value)} />
      <button className="btn primary">Apply</button>
    </form>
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
function Plain({ page, system }: { page: Page; system: System }) {
  if (unreadable(page)) return <Nothing title="Nothing to show"><p>{page.problem}</p></Nothing>;
  return (
    <Grid columns={page.columns} count={page.rows.length} rowAt={(i) => page.rows[i]}
      onCopy={(row, col) => void system.copy(row.cells[col].text)} />
  );
}

function Structure(props: ViewProps) {
  const { api, system, conn, tab, patch, query, note } = props;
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
        <span className="sp" />
        {part === "Indexes" && (
          <button className="btn" onClick={() => void api.IndexSQL(refOf(conn, tab)).then(query)}><Icon name="plus" />New index</button>
        )}
      </div>
      {page ? <Plain key={page.part} page={page.page} system={system} /> : <div className="gridwrap" />}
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
