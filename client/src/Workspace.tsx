// One open connection: top bar, sidebar, tabs and the current tab.
import { useEffect, useState } from "react";
import { type Note, ObjectView, type ViewProps } from "./ObjectView";
import { Sidebar } from "./Sidebar";
import { SqlView } from "./SqlView";
import { type Space, type Tab, closeTab, current, newQuery, openObject, patchTab, path, refOf, withDatabase } from "./state";
import type { Api, System } from "./types";
import { Badge, Icon, KindIcon } from "./ui";

export type Action = "edit" | "refresh" | "reconnect" | "disconnect" | "delete";

interface Props {
  api: Api;
  system: System;
  space: Space;
  update: (change: (s: Space) => Space) => void;
  home: () => void;
  find: () => void;
  act: (action: Action) => void;
  toast: (text: string) => void;
  failed: (e: unknown) => void;
  confirm: (why: string, sql: string, run: () => void) => void;
}

export function Workspace({ api, system, space, update, home, find, act, toast, failed, confirm }: Props) {
  const [menu, setMenu] = useState(false);
  const [note, setNote] = useState<Note & { tab: number }>({ text: "", tab: 0 });
  const connection = space.data.connection;
  const tab = current(space);
  // A message belongs to the tab it was said about.
  // A database is read the first time it is opened, and again after a refresh.
  const wanted = space.data.databases.find((d) => !d.loaded && space.open[path(d.name)])?.name;
  useEffect(() => {
    if (!wanted) return;
    api.Database(connection.name, wanted).then(
      (database) => update((s) => withDatabase(s, database)),
      (e) => {
        update((s) => ({ ...s, open: { ...s.open, [path(wanted)]: false } }));
        failed(e);
      },
    );
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [wanted]);

  const say = (n: Note) => setNote({ ...n, tab: space.cur });

  const query = (sql: string) => update((s) => newQuery(s, sql));

  function close(t: Tab) {
    // Closing must not silently lose staged edits.
    if (t.unsaved) {
      update((s) => ({ ...s, cur: t.id }));
      setNote({ text: `Commit or discard the unsaved changes in ${t.name} before closing it.`, bad: true, tab: t.id });
      return;
    }
    if (!t.name) void api.CloseResult(connection.name, t.id);
    else void api.CloseTable(refOf(connection.name, t));
    update((s) => closeTab(s, t.id));
  }

  const item = (label: string, action: Action, danger?: boolean) => (
    <button role="menuitem" className={danger ? "mi danger-item" : "mi"} onClick={() => { setMenu(false); act(action); }}>{label}</button>
  );

  const view: ViewProps | undefined = tab && {
    api, system, conn: connection.name, tab, toast, say,
    // SQL written about an object runs where the object is.
    query: (sql: string) => update((s) => newQuery(s, sql, tab.db)),
    note: note.tab === tab.id ? note : { text: "" },
    patch: (patch) => update((s) => patchTab(s, tab.id, patch)),
  };

  return (
    <div className="workspace">
      <header className="top">
        <button className="btn quiet" onClick={home}><Icon name="back" />Connections</button>
        <div className="anchor">
          <button className="btn conn" aria-haspopup="menu" aria-expanded={menu} onClick={() => setMenu(!menu)}>
            <Badge engine={connection.engine} />
            <b>{connection.name}</b>
            <span className="dotok" />
            <span className="chev">▾</span>
          </button>
          {menu && (
            <>
              <div className="catch" onMouseDown={() => setMenu(false)} />
              <div className="menu" role="menu">
                <div className="who">
                  <Badge engine={connection.engine} />
                  <div>
                    <strong>{connection.name}</strong>
                    <span>{connection.address}</span>
                    <small>{connection.server} · Connected</small>
                  </div>
                </div>
                <hr />
                {item("Edit connection", "edit")}
                {item("Refresh schema", "refresh")}
                {item("Reconnect", "reconnect")}
                <hr />
                {item("Disconnect", "disconnect")}
                {item("Delete connection", "delete", true)}
              </div>
            </>
          )}
        </div>
        <span className="sp" />
        <button className="btn" onClick={find}><Icon name="search" />Search<kbd>⌘P</kbd></button>
      </header>
      <div className="mid">
        <Sidebar space={space}
          toggle={(id, db) => update((s) => ({ ...s, db, open: { ...s.open, [id]: !s.open[id] } }))}
          open={(db, schema, kind, name) => update((s) => openObject(s, db, schema, kind, name))} />
        <main className="main">
          <div className="tabs" role="tablist">
            {space.tabs.map((t) => (
              <div key={t.id} className={t.id === space.cur ? "tab on" : "tab"}>
                <button role="tab" aria-selected={t.id === space.cur} className="name" onClick={() => update((s) => ({ ...s, cur: t.id, db: t.db }))}>
                  {t.name && <KindIcon kind={t.kind} />}
                  <span className="cut">{t.title}</span>
                  {t.unsaved > 0 && <span className="dot">●</span>}
                </button>
                <button className="x" aria-label={`Close ${t.title}`} onClick={() => close(t)}>×</button>
              </div>
            ))}
            <button className="btn quiet add" aria-label="New query" onClick={() => query("")}><Icon name="plus" /></button>
          </div>
          <div className="body">
            {!view ? (
              <div className="empty center">Pick a table on the left, or press ⌘T for a new query.</div>
            ) : view.tab.view === "sql" ? (
              <SqlView key={view.tab.id} {...view} confirm={confirm} />
            ) : (
              <ObjectView key={view.tab.id} {...view} />
            )}
          </div>
        </main>
      </div>
    </div>
  );
}
