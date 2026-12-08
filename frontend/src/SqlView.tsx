import { useEffect, useRef, useState } from "react";
import { message } from "./ConnectionDialog";
import { Grid } from "./Grid";
import { useBlocks } from "./rows";
import type { ViewProps } from "./ObjectView";
import type { Result, Row } from "./types";

export function SqlView({ api, system, conn, tab, patch, note, say, toast, confirm }: ViewProps & {
  confirm: (why: string, sql: string, run: () => void) => void;
}) {
  const editor = useRef<HTMLTextAreaElement>(null);
  const numbers = useRef<HTMLDivElement>(null);
  const [picked, setPicked] = useState(false); // is part of the query selected?
  const failed = (e: unknown) => say({ text: message(e), bad: true });

  const execute = (sql: string) => void api.Run(conn, tab.db, tab.id, sql).then((result) => patch({ result }), failed);

  // The selected text, or "" when nothing worth running is selected.
  function selection() {
    const el = editor.current!;
    const text = el.value.slice(el.selectionStart, el.selectionEnd);
    return text.trim() ? text : "";
  }

  function copy() {
    const part = selection();
    void system.copy(part || tab.sql).then(() => toast(part ? "Selection copied" : "Query copied"), failed);
  }

  // Runs the selection if there is one, otherwise the whole editor.
  function run() {
    const sql = selection() || editor.current!.value;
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
        <textarea ref={editor} aria-label="SQL" wrap="off" spellCheck={false} autoCapitalize="off" autoCorrect="off" autoFocus
          value={tab.sql} onChange={(e) => patch({ sql: e.target.value })} onSelect={() => setPicked(!!selection())}
          onScroll={(e) => (numbers.current!.style.transform = `translateY(${-e.currentTarget.scrollTop}px)`)} />
      </div>
      {tab.result?.ran ? (
        <Results key={tab.result.id} api={api} system={system} conn={conn} tab={tab} result={tab.result} failed={failed} />
      ) : (
        <div className="empty fill">{tab.result ? tab.result.status : "Nothing has run yet."}</div>
      )}
      <div className="foot">
        <span>{tab.result?.ran ? tab.result.status : ""}</span>
        <span className={note.bad ? "message bad" : "message"} role="status">{note.text}</span>
        <span className="sp" />
        {/* Keeping the focus in the editor keeps the selection highlighted. */}
        <button className="btn quiet" disabled={!tab.sql} onMouseDown={(e) => e.preventDefault()} onClick={copy}>Copy</button>
        <button className="btn primary" onMouseDown={(e) => e.preventDefault()} onClick={run}>{picked ? "Run selection" : "Run"}<kbd>⌘↵</kbd></button>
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
