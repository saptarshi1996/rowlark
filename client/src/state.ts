// What the window remembers about each open connection. Pure functions, no React.
import type { Database, Ref, Result, Workspace } from "./types";

export type View = "data" | "structure" | "source" | "sql";

/** One open object or query. It keeps its own view, filter, sort and SQL. */
export interface Tab {
  id: number;
  title: string;
  db: string;
  schema: string;
  name: string; // "" for a query tab
  kind: string;
  view: View;
  part: string; // the section of the Structure view
  where: string;
  filtering: boolean;
  sort: number;
  desc: boolean;
  sql: string;
  result: Result | null;
  running: boolean;
  unsaved: number;
}

export interface Space {
  data: Workspace;
  tabs: Tab[];
  cur: number; // id of the shown tab
  next: number; // the next tab id
  open: Record<string, boolean>; // expanded lines of the sidebar
  db: string; // where a new query runs
}

export const hasRows = (kind: string) => kind === "Tables" || kind === "Views" || kind === "Materialized views";

/** The key of a sidebar line. Names can hold any character but NUL. */
export const path = (...parts: string[]) => parts.join("\u0000");

export const current = (s: Space) => s.tabs.find((t) => t.id === s.cur);

export const refOf = (conn: string, t: Tab): Ref => ({ conn, db: t.db, schema: t.schema, name: t.name, kind: t.kind });

const blank = { name: "", schema: "", kind: "", part: "Columns", where: "", filtering: false, sort: -1, desc: false, sql: "", result: null, running: false, unsaved: 0 };

function add(s: Space, tab: Omit<Tab, "id">): Space {
  return { ...s, tabs: [...s.tabs, { ...tab, id: s.next }], cur: s.next, next: s.next + 1 };
}

/** Shows an object's tab, opening one if needed, and expands the sidebar to it. */
export function openObject(s: Space, db: string, schema: string, kind: string, name: string): Space {
  const open = { ...s.open, [path(db)]: true, [path(db, schema)]: true, [path(db, schema, kind)]: true };
  const next = { ...s, db, open };
  const found = s.tabs.find((t) => t.db === db && t.schema === schema && t.kind === kind && t.name === name);
  if (found) return { ...next, cur: found.id };
  return add(next, { ...blank, title: name, db, schema, name, kind, view: hasRows(kind) ? "data" : "source" });
}

/** Opens a query tab holding sql. Nothing runs until the user says so. */
export function newQuery(s: Space, sql: string, db = s.db): Space {
  // The lowest number no open query has, so closing them all starts again at 1.
  const taken = new Set(s.tabs.filter((t) => !t.name).map((t) => t.title));
  let n = 1;
  while (taken.has(`Query ${n}`)) n++;
  return add({ ...s, db }, { ...blank, title: `Query ${n}`, db, view: "sql", sql });
}

export function patchTab(s: Space, id: number, patch: Partial<Tab>): Space {
  return { ...s, tabs: s.tabs.map((t) => (t.id === id ? { ...t, ...patch } : t)) };
}

export function closeTab(s: Space, id: number): Space {
  const i = s.tabs.findIndex((t) => t.id === id);
  const tabs = s.tabs.filter((t) => t.id !== id);
  const cur = s.cur === id ? (tabs[Math.min(i, tabs.length - 1)]?.id ?? 0) : s.cur;
  return { ...s, tabs, cur };
}

/** A connection seen for the first time shows its first table. */
export function newSpace(data: Workspace): Space {
  const s: Space = { data, tabs: [], cur: 0, next: 1, open: {}, db: data.databases[0]?.name ?? "" };
  const db = data.databases[0];
  const schema = db?.schemas[0];
  const folder = schema?.folders[0];
  if (!folder?.objects[0]) return s;
  return openObject(s, db.name, schema.name, folder.kind, folder.objects[0].name);
}

/** Takes in one database that has now been read. */
export function withDatabase(s: Space, database: Database): Space {
  const databases = s.data.databases.map((d) => (d.name === database.name ? database : d));
  return { ...s, data: { ...s.data, databases } };
}

/** Takes in a reloaded tree. Tabs of databases that are gone are closed. */
export function reload(s: Space, data: Workspace): Space {
  const names = data.databases.map((d) => d.name);
  const tabs = s.tabs.filter((t) => names.includes(t.db));
  const cur = tabs.some((t) => t.id === s.cur) ? s.cur : (tabs[0]?.id ?? 0);
  const db = names.includes(s.db) ? s.db : (names[0] ?? "");
  return { ...s, data, tabs, cur, db };
}

export interface Found {
  db: string;
  schema: string;
  kind: string;
  name: string;
}

/** The objects of one connection whose database, schema or name hold q. */
export function search(databases: Database[], q: string): Found[] {
  const needle = q.toLowerCase();
  return databases.flatMap((d) =>
    d.schemas.flatMap((s) =>
      s.folders.flatMap((f) =>
        f.objects
          .filter((o) => `${d.name} ${s.name} ${o.name}`.toLowerCase().includes(needle))
          .map((o) => ({ db: d.name, schema: s.name, kind: f.kind, name: o.name })),
      ),
    ),
  );
}
