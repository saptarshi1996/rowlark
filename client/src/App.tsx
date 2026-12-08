// The window: the home page or one connection, with dialogs and the toast above.
import { useCallback, useEffect, useRef, useState } from "react";
import { blankForm, ConnectionDialog, message } from "./ConnectionDialog";
import { Address, AskConnection, ConfirmSQL, Search, Shortcuts } from "./Dialogs";
import { Home } from "./Home";
import { newQuery, newSpace, openObject, reload, type Space } from "./state";
import type { Api, Connection, Form, Home as HomeData, System } from "./types";
import { plural } from "./ui";
import { type Action, Workspace } from "./Workspace";

export const TOAST_MS = 2500;

type Dialog =
  | { kind: "form"; old: string; initial: Form }
  | { kind: "delete"; connection: Connection; unsaved: number }
  | { kind: "ask"; action: "refresh" | "reconnect" | "disconnect"; connection: Connection; unsaved: number }
  | { kind: "sql"; why: string; sql: string; run: () => void }
  | { kind: "shortcuts" | "address" | "search" };

const asks = {
  refresh: { title: "Refresh schema?", note: "Reloads the databases, tables and other objects in the sidebar.", ok: "Refresh", done: "Schema refreshed" },
  reconnect: { title: "Reconnect?", note: "Closes the connection and opens it again. Anything still running on it is stopped.", ok: "Reconnect", done: "Reconnected" },
  disconnect: { title: "Disconnect?", note: "Closes the connection and goes back to the home page.", ok: "Disconnect", done: "Disconnected" },
};

const lost = (n: number) => (n ? `${plural(n, "unsaved change")} will be lost.` : undefined);

export function App({ api, system }: { api: Api; system: System }) {
  const [home, setHome] = useState<HomeData | null>(null);
  const [conn, setConn] = useState(""); // "" is the home page
  const [spaces, setSpaces] = useState<Record<string, Space>>({}); // kept while another is on screen
  const [dialog, setDialog] = useState<Dialog | null>(null);
  const [toast, setToast] = useState("");
  const [error, setError] = useState("");
  const [connecting, setConnecting] = useState("");
  const busy = useRef(false); // one connection is opened at a time
  const timer = useRef<ReturnType<typeof setTimeout>>(undefined);
  const space = spaces[conn];

  const notify = useCallback((text: string) => {
    clearTimeout(timer.current);
    setToast(text);
    timer.current = setTimeout(() => setToast(""), TOAST_MS);
  }, []);
  // Failures stay until they have been read: they never go in a toast.
  const failed = (e: unknown) => setError(message(e));
  const refreshHome = useCallback(() => api.Home().then((h) => {
    setHome(h);
    if (h.problem) setError(h.problem);
  }), [api]);
  const close = () => setDialog(null);

  useEffect(() => void refreshHome(), [refreshHome]);

  const update = (name: string) => (change: (s: Space) => Space) =>
    setSpaces((all) => (all[name] ? { ...all, [name]: change(all[name]) } : all));

  // A server can take a while: say so, and do not start twice.
  async function open(name: string) {
    busy.current = true;
    setConnecting(name);
    try {
      return await api.Open(name);
    } finally {
      busy.current = false;
      setConnecting("");
    }
  }

  async function connect(name: string) {
    if (busy.current) return;
    try {
      const data = await open(name);
      setSpaces((all) => ({ ...all, [name]: all[name] ? reload(all[name], data) : newSpace(data) }));
      setConn(name);
      setError("");
      await refreshHome();
    } catch (e) {
      failed(e);
    }
  }

  function showHome() {
    // Leaving an open cell editor saves it.
    (document.activeElement as HTMLElement | null)?.blur();
    setConn("");
    void refreshHome();
  }

  const forget = (name: string) => setSpaces(({ [name]: _, ...rest }) => rest);

  function editConnection(name: string) {
    api.Form(name).then((initial) => setDialog({ kind: "form", old: name, initial }), failed);
  }

  async function askDelete(name: string) {
    const connection = home!.connections.find((c) => c.name === name)!;
    setDialog({ kind: "delete", connection, unsaved: await api.Unsaved(name) });
  }

  async function saved(old: string, name: string, andConnect: boolean) {
    close();
    await refreshHome();
    if (old && spaces[old]) {
      let data;
      try {
        data = await open(name);
      } catch (e) {
        // The open tabs belong to settings that no longer connect.
        forget(old);
        showHome();
        throw e;
      }
      setSpaces(({ [old]: was, ...rest }) => ({ ...rest, [name]: reload(was, data) }));
      if (conn === old) setConn(name);
    }
    if (andConnect) await connect(name);
    else notify("Connection saved");
  }

  async function remove(name: string) {
    close();
    await api.Delete(name);
    forget(name);
    setConn("");
    await refreshHome();
    notify("Connection deleted");
  }

  async function answer(action: keyof typeof asks, name: string) {
    close();
    if (action === "disconnect") {
      await api.Disconnect(name);
      forget(name);
      showHome();
    } else {
      const data = await open(name);
      update(name)((s) => reload(s, data));
    }
    notify(asks[action].done);
  }

  async function act(action: Action) {
    const connection = space.data.connection;
    if (action === "edit") editConnection(conn);
    else if (action === "delete") setDialog({ kind: "delete", connection, unsaved: await api.Unsaved(conn) });
    else setDialog({ kind: "ask", action, connection, unsaved: await api.Unsaved(conn) });
  }

  const newConnection = () => setDialog({ kind: "form", old: "", initial: blankForm });

  useEffect(() => {
    const key = (e: KeyboardEvent) => {
      if (e.key === "Escape") return close();
      if (!e.metaKey || dialog) return;
      const k = e.key.toLowerCase();
      const run = (f: () => void) => {
        e.preventDefault();
        f();
      };
      if (e.shiftKey && k === "o") run(showHome);
      else if (k === "n") run(newConnection);
      else if (k >= "1" && k <= "9") run(() => { const r = home?.recent[Number(k) - 1]; if (r) void connect(r.name); });
      else if (space && (k === "p" || k === "k")) run(() => setDialog({ kind: "search" }));
      else if (space && k === "t") run(() => update(conn)((s) => newQuery(s, "")));
    };
    window.addEventListener("keydown", key);
    return () => window.removeEventListener("keydown", key);
  });

  // Anything that got cut off shows its whole text when pointed at.
  useEffect(() => {
    const hover = (e: Event) => {
      const el = (e.target as HTMLElement).closest<HTMLElement>(".cut, strong, .id > span, .who span, .conn b, td, th b");
      if (!el) return;
      if (el.scrollWidth > el.clientWidth) el.title = el.textContent ?? "";
      else el.removeAttribute("title");
    };
    document.addEventListener("mouseover", hover);
    return () => document.removeEventListener("mouseover", hover);
  }, []);

  if (!home) return <div className="app" />;

  return (
    <div className="app">
      {space ? (
        <Workspace key={conn} api={api} system={system} space={space} update={update(conn)} home={showHome}
          find={() => setDialog({ kind: "search" })} act={(a) => void act(a)} toast={notify} failed={failed}
          confirm={(why, sql, run) => setDialog({ kind: "sql", why, sql, run })} />
      ) : (
        <Home home={home} connect={(n) => void connect(n)} add={newConnection} edit={editConnection}
          remove={(n) => void askDelete(n)} shortcuts={() => setDialog({ kind: "shortcuts" })}
          github={() => void system.open(home.repository).catch(() => setDialog({ kind: "address" }))} />
      )}

      {dialog?.kind === "form" && (
        <ConnectionDialog api={api} old={dialog.old} initial={dialog.initial} cancel={close}
          saved={(name, andConnect) => void saved(dialog.old, name, andConnect).catch(failed)} />
      )}
      {dialog?.kind === "delete" && (
        <AskConnection danger title="Delete connection?" ok="Delete" connection={dialog.connection} cancel={close}
          note="This removes the connection from the list. The database is not touched." warn={lost(dialog.unsaved)}
          confirm={() => void remove(dialog.connection.name).catch(failed)} />
      )}
      {dialog?.kind === "ask" && (
        <AskConnection title={asks[dialog.action].title} note={asks[dialog.action].note} ok={asks[dialog.action].ok}
          connection={dialog.connection} cancel={close} warn={dialog.action === "disconnect" ? lost(dialog.unsaved) : undefined}
          confirm={() => void answer(dialog.action, dialog.connection.name).catch(failed)} />
      )}
      {dialog?.kind === "sql" && (
        <ConfirmSQL why={dialog.why} sql={dialog.sql} cancel={close} confirm={() => { close(); dialog.run(); }} />
      )}
      {dialog?.kind === "shortcuts" && <Shortcuts close={close} />}
      {dialog?.kind === "address" && <Address url={home.repository} close={close} />}
      {dialog?.kind === "search" && space && (
        <Search databases={space.data.databases} close={close} pick={(f) => {
          close();
          update(conn)((s) => openObject(s, f.db, f.schema, f.kind, f.name));
        }} />
      )}

      {(connecting || toast) && <div className="toast" role="status">{connecting ? `Connecting to ${connecting}…` : toast}</div>}
      {error && (
        <div className="error" role="alert">
          <span>{error}</span>
          <button className="btn" onClick={() => setError("")}>Close</button>
        </div>
      )}
    </div>
  );
}
