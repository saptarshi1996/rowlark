// Our own data grid. Only the rows in view are in the page, and rows are asked
// for in blocks, so memory does not grow with the size of a table.
import { type KeyboardEvent, type MouseEvent, type PointerEvent, useCallback, useEffect, useLayoutEffect, useRef, useState } from "react";
import { mapping } from "./scroll";
import type { Api, Column, Page, Query, Ref, Row } from "./types";

export const ROW = 32;
const HEAD = 36; // the header row, which stays in view
const CHAR = 8.4; // width of one character of the data font at 14px
const PAD = 32;
const MIN_WIDTH = 64;
const MAX_WIDTH = 360;
const SPARE = 10; // rows drawn above and below the view
export const BLOCK = 200;
const KEPT = 5; // blocks held in memory

export const widthOf = (c: Column) => Math.max(MIN_WIDTH, Math.min(MAX_WIDTH, Math.ceil(c.chars * CHAR) + PAD));

/** The rows of a table that are near the view, fetched as they are needed. */
export function useRows(api: Api, ref: Ref, query: Omit<Query, "offset" | "limit">, version: number) {
  return useBlocks((offset, limit) => api.Rows(ref, { ...query, offset, limit }), JSON.stringify([ref, query, version]));
}

/** Reads blocks of rows as the view reaches them. A new key starts again. */
export function useBlocks(read: (offset: number, limit: number) => Promise<Page>, key: string) {
  const [state, setState] = useState<{ gen: number; page: Page | null; blocks: Map<number, Row[]> }>({ gen: 0, page: null, blocks: new Map() });
  const gen = useRef(0);
  const asked = useRef(new Set<number>());
  const range = useRef<[number, number]>([0, 0]);

  const fetchBlock = useCallback((block: number) => {
    if (asked.current.has(block)) return;
    asked.current.add(block);
    const mine = gen.current;
    void read(block * BLOCK, BLOCK).then((page) => {
      if (mine !== gen.current) return; // the table, filter or sort has changed since
      setState((s) => {
        // Old rows stay on screen until the new ones arrive.
        const blocks = new Map(s.gen === mine ? s.blocks : []);
        blocks.set(block, page.rows);
        while (blocks.size > KEPT) {
          const far = [...blocks.keys()].sort((a, b) => Math.abs(b - block) - Math.abs(a - block))[0];
          blocks.delete(far);
          asked.current.delete(far);
        }
        return { gen: mine, page, blocks };
      });
    });
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [key]);

  const need = useCallback((first: number, last: number) => {
    range.current = [first, last];
    for (let b = Math.floor(first / BLOCK); b <= Math.floor(Math.max(first, last - 1) / BLOCK); b++) fetchBlock(b);
  }, [fetchBlock]);

  useEffect(() => {
    gen.current++;
    asked.current = new Set();
    need(...range.current);
  }, [need]);

  const rowAt = (i: number) => state.blocks.get(Math.floor(i / BLOCK))?.[i % BLOCK];
  return { page: state.page, rowAt, need };
}

export interface Edit {
  /** The whole value of a cell, which the grid may only hold the start of. */
  value: (row: Row, col: number) => Promise<{ text: string; null: boolean }>;
  save: (row: Row, col: number, text: string) => void;
}

interface Props {
  columns: Column[];
  count: number;
  rowAt: (i: number) => Row | undefined;
  need?: (first: number, last: number) => void;
  numbered?: boolean;
  sort?: { col: number; desc: boolean };
  onSort?: (col: number) => void;
  edit?: Edit;
  onCopy?: (row: Row, col: number) => void;
  onMenu?: (row: Row, col: number, x: number, y: number, startEdit: () => void) => void;
}

export function Grid({ columns, count, rowAt, need, numbered, sort, onSort, edit, onCopy, onMenu }: Props) {
  const box = useRef<HTMLDivElement>(null);
  const [at, setAt] = useState({ top: 0, offset: 0 }); // the scrollbar, and where that is in the rows
  const now = useRef(at); // the same, for events that arrive before the next draw
  const [size, setSize] = useState({ width: 0, height: 640 });
  const [sel, setSel] = useState<{ row: number; col: number } | null>(null);
  const [editing, setEditing] = useState(false);
  const [resized, setResized] = useState<number[] | null>(null);

  useLayoutEffect(() => {
    const el = box.current!;
    const measure = () => setSize({ width: el.clientWidth, height: el.clientHeight || 640 });
    measure();
    if (typeof ResizeObserver === "undefined") return;
    const watch = new ResizeObserver(measure);
    watch.observe(el);
    return () => watch.disconnect();
  }, []);

  // A different filter or sort puts other rows at these positions.
  useEffect(() => {
    setSel(null);
    setEditing(false);
  }, [sort?.col, sort?.desc, count]);

  const view = size.height - HEAD;
  const map = mapping(count * ROW, view);
  const place = (top: number, offset: number) => setAt((now.current = { top, offset }));

  const first = Math.max(0, Math.min(count, Math.floor(at.offset / ROW) - SPARE));
  const last = Math.min(count, first + Math.ceil(size.height / ROW) + 2 * SPARE);
  const drawn = (last - first) * ROW;
  // The space standing in for the rows that are not drawn.
  const above = map.scaled ? Math.max(0, Math.min(map.tall - drawn, at.top - (at.offset - first * ROW))) : first * ROW;
  const below = map.tall - above - drawn;
  useEffect(() => need?.(first, last), [need, first, last]);

  // A filter or a resize changes what a scrollbar position stands for.
  useEffect(() => {
    const top = box.current!.scrollTop;
    place(top, map.offset(top));
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [count, view]);

  function scrolled() {
    const top = box.current!.scrollTop;
    // Not an echo of our own go(): the user moved the scrollbar.
    const echo = map.scaled && Math.abs(top - map.top(now.current.offset)) < 1.5;
    place(top, echo ? now.current.offset : map.offset(top));
  }

  function go(offset: number) {
    const el = box.current!;
    const to = Math.max(0, Math.min(count * ROW - view, offset));
    el.scrollTop = map.top(to);
    place(el.scrollTop, to);
  }

  // When the scrollbar is scaled, the browser would carry a wheel or trackpad
  // many times too far, so move by its distance ourselves.
  useEffect(() => {
    const el = box.current!;
    const wheel = (e: WheelEvent) => {
      if (!map.scaled || e.ctrlKey || Math.abs(e.deltaX) > Math.abs(e.deltaY)) return;
      e.preventDefault();
      el.scrollLeft += e.deltaX;
      const unit = e.deltaMode === 1 ? ROW : e.deltaMode === 2 ? view : 1;
      go(now.current.offset + e.deltaY * unit);
    };
    el.addEventListener("wheel", wheel, { passive: false });
    return () => el.removeEventListener("wheel", wheel);
  });

  const gutter = numbered ? Math.max(56, String(count).length * 8 + 24) : 0;
  const natural = columns.map(widthOf);
  const total = natural.reduce((a, b) => a + b, 0);
  // Spare width is shared out until the user sizes a column themselves.
  const grow = total ? Math.max(1, (size.width - gutter) / total) : 1;
  const widths = resized?.length === columns.length ? resized : natural.map((w) => Math.floor(w * grow));

  function resize(e: PointerEvent, col: number) {
    e.preventDefault();
    e.stopPropagation();
    const from = e.clientX;
    const start = widths;
    const move = (ev: globalThis.PointerEvent) => setResized(start.map((w, i) => (i === col ? Math.max(MIN_WIDTH, w + ev.clientX - from) : w)));
    const up = () => {
      window.removeEventListener("pointermove", move);
      window.removeEventListener("pointerup", up);
    };
    window.addEventListener("pointermove", move);
    window.addEventListener("pointerup", up);
  }

  function pick(row: number, col: number) {
    // Clicking the cell that is already selected edits it.
    if (sel?.row === row && sel.col === col) setEditing(!!edit);
    else {
      setSel({ row, col });
      setEditing(false);
      box.current!.focus();
    }
  }

  function reveal(row: number) {
    if (row * ROW < now.current.offset) go(row * ROW);
    else if ((row + 1) * ROW > now.current.offset + view) go((row + 1) * ROW - view);
  }

  function key(e: KeyboardEvent) {
    if (!sel || editing) return;
    const row = rowAt(sel.row);
    if (e.metaKey && e.key === "c" && row) {
      e.preventDefault();
      onCopy?.(row, sel.col);
      return;
    }
    const moves: Record<string, [number, number]> = { ArrowUp: [-1, 0], ArrowDown: [1, 0], ArrowLeft: [0, -1], ArrowRight: [0, 1] };
    if (e.key === "Enter" && edit) {
      e.preventDefault();
      setEditing(true);
    } else if (moves[e.key]) {
      e.preventDefault();
      const [dr, dc] = moves[e.key];
      const next = { row: Math.max(0, Math.min(count - 1, sel.row + dr)), col: Math.max(0, Math.min(columns.length - 1, sel.col + dc)) };
      setSel(next);
      reveal(next.row);
    }
  }

  function menu(e: MouseEvent, row: Row, r: number, col: number) {
    if (!onMenu) return;
    e.preventDefault();
    setSel({ row: r, col });
    onMenu(row, col, e.clientX, e.clientY, () => setEditing(true));
  }

  const rows = [];
  for (let i = first; i < last; i++) {
    const row = rowAt(i);
    const on = sel?.row === i;
    rows.push(
      <tr key={i} className={on ? "sel" : undefined}>
        {numbered && <td className="gut">{i + 1}</td>}
        {columns.map((column, c) => {
          const cell = row?.cells[c];
          const cur = on && sel.col === c;
          const classes = [column.numeric && "n", cell?.null && "null", cur && "cur", cell?.edited && "edited"].filter(Boolean).join(" ");
          return (
            <td key={c} className={classes || undefined} onClick={() => row && pick(i, c)} onContextMenu={(e) => row && menu(e, row, i, c)}>
              {cur && editing && row && edit ? (
                <CellEditor label={column.name} row={row} col={c} edit={edit} done={() => { setEditing(false); box.current?.focus(); }} />
              ) : cell ? (cell.null ? "NULL" : oneLine(cell.text)) : ""}
            </td>
          );
        })}
      </tr>,
    );
  }

  return (
    <div className="gridwrap" ref={box} tabIndex={0} onKeyDown={key} onScroll={scrolled}>
      <table style={{ width: gutter + widths.reduce((a, b) => a + b, 0) }}>
        <colgroup>
          {numbered && <col style={{ width: gutter }} />}
          {widths.map((w, i) => <col key={i} style={{ width: w }} />)}
        </colgroup>
        <thead>
          <tr>
            {numbered && <th />}
            {columns.map((c, i) => (
              <th key={i} className={c.numeric ? "n" : undefined} onClick={() => onSort?.(i)} aria-sort={sort?.col === i ? (sort.desc ? "descending" : "ascending") : undefined}>
                <b>{c.name}{sort?.col === i && (sort.desc ? " ▼" : " ▲")}</b>
                <i className="grip" onPointerDown={(e) => resize(e, i)} onClick={(e) => e.stopPropagation()} />
              </th>
            ))}
          </tr>
        </thead>
        <tbody>
          {above > 0 && <tr style={{ height: above }} aria-hidden="true" />}
          {rows}
          {below > 0 && <tr style={{ height: below }} aria-hidden="true" />}
        </tbody>
      </table>
      {count === 0 && <div className="empty">No rows.</div>}
    </div>
  );
}

// A cell is one line.
const oneLine = (text: string) => text.replace(/\r?\n/g, "↵");

// A textarea, not an input: an input silently drops line breaks.
function CellEditor({ label, row, col, edit, done }: { label: string; row: Row; col: number; edit: Edit; done: () => void }) {
  const area = useRef<HTMLTextAreaElement>(null);
  const loaded = useRef<{ shown: string; crlf: boolean } | null>(null);
  const finished = useRef(false);

  useEffect(() => {
    void edit.value(row, col).then((v) => {
      const el = area.current;
      if (!el) return;
      el.value = v.null ? "" : v.text;
      // The textarea turns CRLF into LF. Remember, so that it can be put back.
      loaded.current = { shown: el.value, crlf: v.text.includes("\r\n") };
      el.focus();
      el.select();
    });
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, []);

  function finish(save: boolean) {
    if (finished.current) return;
    finished.current = true;
    const was = loaded.current;
    const text = area.current!.value;
    // An untouched editor changes nothing, so NULL does not silently become ''.
    if (save && was && text !== was.shown) edit.save(row, col, was.crlf ? text.replace(/\n/g, "\r\n") : text);
    done();
  }

  return (
    <textarea
      ref={area} rows={1} aria-label={`Edit ${label}`} spellCheck={false}
      onClick={(e) => e.stopPropagation()}
      onBlur={() => finish(true)}
      onKeyDown={(e) => {
        e.stopPropagation();
        if (e.key === "Escape") finish(false);
        else if (e.key === "Enter" && !e.shiftKey) {
          e.preventDefault();
          finish(true);
        }
      }}
    />
  );
}
