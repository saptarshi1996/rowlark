import { useEffect, useRef, useState } from "react";
import { message } from "./ConnectionDialog";
import { Grid } from "./Grid";
import { highlight } from "./highlight";
import { useBlocks } from "./rows";
import type { ViewProps } from "./ObjectView";
import type { Result, Row } from "./types";
import { Icon, Nothing } from "./ui";

export const COPIED_MS = 1500;

export function SqlView({ api, system, conn, tab, patch, note, say, confirm }: ViewProps & {
  confirm: (why: string, sql: string, run: () => void) => void;
}) {
  const editor = useRef<HTMLTextAreaElement>(null);
  const numbers = useRef<HTMLDivElement>(null);
  const paint = useRef<HTMLElement>(null);
  const failed = (e: unknown) => say({ text: message(e), bad: true });
  const [copied, setCopied] = useState(false); // the button says so for a moment
  const reset = useRef<ReturnType<typeof setTimeout>>(undefined);
  useEffect(() => () => clearTimeout(reset.current), []);

  // The tab remembers that it is running, so that it still knows after another
  // tab has been shown.
  function execute(sql: string) {
    patch({ running: true, result: null });
    void api.Run(conn, tab.db, tab.id, sql).then(
      (result) => patch({ result, running: false }),
      (e) => {
        patch({ running: false });
        failed(e);
      },
    );
  }

  // The selected text, or "" when nothing worth running is selected.
  function selection() {
    const el = editor.current!;
    const text = el.value.slice(el.selectionStart, el.selectionEnd);
    return text.trim() ? text : "";
  }

  function copy() {
    const part = selection();
    void system.copy(part || tab.sql).then(() => {
      setCopied(true);
      clearTimeout(reset.current);
      reset.current = setTimeout(() => setCopied(false), COPIED_MS);
    }, failed);
  }

  // Always runs the whole editor.
  function run() {
    if (tab.running) return;
    const sql = editor.current!.value;
    say({ text: "" });
    void api.Warning(sql).then((why) => {
      // A prompt only: Confirm always runs it and the server decides.
      if (why) confirm(why, sql, () => execute(sql));
      else execute(sql);
    }, failed);
  }

  useEffect(() => {
    const key = (e: KeyboardEvent) => {
      if (e.metaKey && e.key === "Enter") {
        e.preventDefault();
        run();
      } else if (e.metaKey && e.key === "c" && document.activeElement === editor.current && tab.sql) {
        // The same as the button: the selection, or the whole query.
        e.preventDefault();
        copy();
      }
    };
    window.addEventListener("keydown", key);
    return () => window.removeEventListener("keydown", key);
  });

  return (
    <>
      <div className="editor">
        <div className="linenos" aria-hidden="true">
          <div ref={numbers}>{tab.sql.split("\n").map((_, i) => i + 1).join("\n")}</div>
        </div>
        {/* No wrapping: each number has to stay beside its line. */}
        <div className="code">
          {/* The coloured copy sits under the textarea, whose own text is see-through. */}
          <pre className="paint" aria-hidden="true">
            <code ref={paint}>
              {highlight(tab.sql).map((t, i) => <span key={i} className={`t-${t.kind}`}>{t.text}</span>)}
              {"\n "}
            </code>
          </pre>
          <textarea ref={editor} aria-label="SQL" wrap="off" spellCheck={false} autoCapitalize="off" autoCorrect="off" autoFocus
            value={tab.sql} onChange={(e) => patch({ sql: e.target.value })}
            onScroll={(e) => {
              const { scrollTop, scrollLeft } = e.currentTarget;
              numbers.current!.style.transform = `translateY(${-scrollTop}px)`;
              paint.current!.style.transform = `translate(${-scrollLeft}px, ${-scrollTop}px)`;
            }} />
        </div>
      </div>
      {!!tab.result?.notices.length && (
        <div className="notices" role="log">
          {tab.result.notices.map((n, i) => <div key={i}>{n}</div>)}
        </div>
      )}
      {tab.running ? (
        <Nothing title="Running…" />
      ) : !tab.result ? (
        <Nothing title="Nothing has run yet." />
      ) : tab.result.ran ? (
        <Results key={tab.result.id} api={api} system={system} conn={conn} tab={tab} result={tab.result} failed={failed} />
      ) : tab.result.failed ? (
        <Nothing title="Query failed"><p>{tab.result.status}</p></Nothing>
      ) : (
        <Nothing title={tab.result.status} />
      )}
      <div className="foot">
        <span className="where" title="The database this query runs in"><Icon name="db" />{tab.db}</span>
        {tab.result?.transaction && (
          <span className="pend">{tab.result.transaction === "open" ? "Transaction open" : "Transaction failed: run ROLLBACK"}</span>
        )}
        <span>{tab.result?.ran ? tab.result.status : ""}</span>
        <span className={note.bad ? "message bad" : "message"} role="status">{note.text}</span>
        <span className="sp" />
        {/* Keeping the focus in the editor keeps the selection highlighted for Copy. */}
        <button className="btn quiet" disabled={!tab.sql} onMouseDown={(e) => e.preventDefault()} onClick={copy}>{copied ? "Copied" : "Copy"}<kbd>⌘C</kbd></button>
        {tab.running ? (
          <button className="btn" onClick={() => void api.Stop(conn, tab.id).catch(failed)}>Cancel</button>
        ) : (
          <button className="btn primary" onMouseDown={(e) => e.preventDefault()} onClick={run}>Run<kbd>⌘↵</kbd></button>
        )}
      </div>
    </>
  );
}

// The rows stay in Go and arrive in blocks. The first came with the run.
function Results({ api, system, conn, tab, result, failed }: Pick<ViewProps, "api" | "system" | "conn" | "tab"> & {
  result: Result;
  failed: (e: unknown) => void;
}) {
  const { rowAt, need } = useBlocks((offset, limit) => api.Results(conn, tab.id, offset, limit), String(result.id));
  const copy = (row: Row, col: number) =>
    void api.ResultValue(conn, tab.id, row.id, col).then((v) => system.copy(v.null ? "NULL" : v.text), failed);
  return (
    <Grid numbered reset={result.id} columns={result.page.columns} count={result.page.matched} rowAt={(i) => rowAt(i) ?? result.page.rows[i]} need={need} onCopy={copy} />
  );
}
