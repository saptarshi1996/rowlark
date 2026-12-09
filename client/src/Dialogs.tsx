// The smaller dialogs: confirmations, shortcuts and search.
import { useState } from "react";
import { type Found, search } from "./state";
import type { Connection, Database } from "./types";
import { Badge, Dialog, KindIcon } from "./ui";

/** A question about one connection, naming it in full. */
export function AskConnection({ title, connection, note, warn, ok, danger, cancel, confirm }: {
  title: string; connection: Connection; note: string; warn?: string; ok: string; danger?: boolean;
  cancel: () => void; confirm: () => void;
}) {
  return (
    <Dialog small title={title} foot={
      <>
        <span className="sp" />
        <button className="btn" autoFocus onClick={cancel}>Cancel</button>
        <button className={danger ? "btn danger" : "btn primary"} onClick={confirm}>{ok}</button>
      </>
    }>
      <div className="who full">
        <Badge engine={connection.engine} />
        <div><strong>{connection.name}</strong><span>{connection.address}</span></div>
      </div>
      <p className="note">{note}</p>
      {warn && <p className="note warn">{warn}</p>}
    </Dialog>
  );
}

/** The one guard before a destructive statement. It never blocks. */
export function ConfirmSQL({ why, sql, cancel, confirm }: { why: string; sql: string; cancel: () => void; confirm: () => void }) {
  return (
    <Dialog title="Are you sure?" foot={
      <>
        <span className="sp" />
        <button className="btn" autoFocus onClick={cancel}>Cancel</button>
        <button className="btn caution" onClick={confirm}>Confirm</button>
      </>
    }>
      <div>{why}</div>
      <pre className="sql">{sql}</pre>
      <p className="note">This is only a prompt. The server decides what is allowed.</p>
    </Dialog>
  );
}

export const shortcutList = [
  ["Search", "⌘P"], ["New connection", "⌘N"], ["Open a recent connection", "⌘1 – ⌘9"],
  ["Connections", "⌘⇧O"], ["New query", "⌘T"], ["Run query", "⌘↵"], ["Commit changes", "⌘S"],
  ["Move between cells", "← ↑ ↓ →"], ["Edit the cell", "↵ or F2"], ["Save and go to the next cell", "Tab"],
  ["See the full value", "Space"], ["Undo the last edit", "⌘Z"],
];

export function Shortcuts({ close }: { close: () => void }) {
  return (
    <Dialog small title="Keyboard shortcuts" foot={<><span className="sp" /><button className="btn" autoFocus onClick={close}>Close</button></>}>
      <div>{shortcutList.map(([what, key]) => <div className="keys" key={what}>{what}<kbd>{key}</kbd></div>)}</div>
    </Dialog>
  );
}

/** Used when no browser could be opened. */
export function Address({ url, close }: { url: string; close: () => void }) {
  return (
    <Dialog small title="Could not open the browser" foot={<><span className="sp" /><button className="btn" autoFocus onClick={close}>Close</button></>}>
      <p className="note">The code is at:</p>
      <div className="selectable">{url}</div>
    </Dialog>
  );
}

/** Finds an object of the open connection. Return opens the first. */
export function Search({ databases, close, pick }: { databases: Database[]; close: () => void; pick: (f: Found) => void }) {
  const [q, setQ] = useState("");
  const hits = search(databases, q);
  return (
    <div className="veil" onMouseDown={(e) => e.target === e.currentTarget && close()}>
      <div className="dlg" role="dialog" aria-modal="true" aria-label="Search">
        <form className="db" onSubmit={(e) => { e.preventDefault(); if (hits[0]) pick(hits[0]); }}>
          <input className="in find" aria-label="Search" placeholder="Search" autoFocus autoComplete="off" spellCheck={false}
            value={q} onChange={(e) => setQ(e.target.value)} />
          <div className="hits">
            {hits.map((h) => (
              <button type="button" className="hit" key={`${h.db}\u0000${h.schema}\u0000${h.kind}\u0000${h.name}`} onClick={() => pick(h)}>
                <KindIcon kind={h.kind} />
                <span className="cut">{h.name}</span>
                <em className="cut">{[h.db, h.schema].filter(Boolean).join(" · ")}</em>
              </button>
            ))}
            {hits.length === 0 && <div className="cap">Nothing matches.</div>}
          </div>
        </form>
      </div>
    </div>
  );
}
