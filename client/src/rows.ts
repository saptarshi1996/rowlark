// Rows are read in blocks as the view reaches them. This keeps the few blocks
// nearby, cancels reads that are no longer wanted, and works out how many rows
// there are.
import { useCallback, useEffect, useRef, useState } from "react";
import type { Api, Page, Query, Ref, Row } from "./types";

export const BLOCK = 200;
const KEPT = 5; // blocks held in memory
export const SLOW = 150; // ms before "Loading…" is worth showing

/** Calls from Go can be cancelled, which stops the work on the server too. */
const cancel = (p: Promise<unknown>) => void (p as { cancel?: () => void }).cancel?.();

interface State {
  gen: number;
  page: Page | null;
  blocks: Map<number, Row[]>;
  end: number | null; // how many rows there are, once a block has shown it
  seen: number; // there are at least this many
  error: string; // why a later block could not be read
}

/**
 * Reads blocks of rows as the view reaches them. A new key starts again; a new
 * view means other rows, so it also starts from the top.
 */
export function useBlocks(read: (offset: number, limit: number) => Promise<Page>, key: string, view = "") {
  const [state, setState] = useState<State>({ gen: 0, page: null, blocks: new Map(), end: null, seen: 0, error: "" });
  const [busy, setBusy] = useState(false);
  const gen = useRef(0);
  const asked = useRef(new Set<number>());
  const running = useRef(new Map<number, Promise<Page>>());
  const range = useRef<[number, number]>([0, 0]);
  const viewed = useRef(view);
  if (viewed.current !== view) {
    viewed.current = view;
    range.current = [0, 0];
  }

  const drop = (block: number) => {
    const p = running.current.get(block);
    if (!p) return;
    // Forgotten first, so that its rejection is ignored.
    running.current.delete(block);
    asked.current.delete(block);
    cancel(p);
  };

  const receive = (mine: number, block: number, page: Page) => {
    const offset = block * BLOCK;
    const failed = !page.columns.length && !!page.problem;
    if (failed) asked.current.delete(block); // so that it can be asked again
    setState((s) => {
      const same = s.gen === mine;
      if (failed) {
        if (same && s.blocks.size) return { ...s, error: page.problem };
        // Nothing could be read this way. The old rows go too, as they may
        // not pass the new filter.
        return { gen: mine, page, blocks: new Map(), end: 0, seen: 0, error: "" };
      }
      // Old rows stay on screen until the new ones arrive.
      const blocks = new Map(same ? s.blocks : []);
      blocks.set(block, page.rows);
      while (blocks.size > KEPT) {
        const far = [...blocks.keys()].sort((a, b) => Math.abs(b - block) - Math.abs(a - block))[0];
        blocks.delete(far);
        asked.current.delete(far);
      }
      const seen = same ? s.seen : 0;
      // An empty block far past the end does not say where the end is.
      const ends = page.matched >= 0 && (page.total >= 0 || page.rows.length > 0 || offset === seen);
      return {
        gen: mine, page, blocks, error: "",
        end: ends ? page.matched : same && page.total < 0 ? s.end : null,
        seen: Math.max(seen, page.rows.length ? offset + page.rows.length : 0),
      };
    });
  };

  const fetchBlock = useCallback((block: number) => {
    if (asked.current.has(block)) return;
    asked.current.add(block);
    const mine = gen.current;
    const p = read(block * BLOCK, BLOCK);
    running.current.set(block, p);
    setBusy(true);
    const done = (page: Page) => {
      if (mine !== gen.current || running.current.get(block) !== p) return; // no longer wanted
      running.current.delete(block);
      setBusy(running.current.size > 0);
      receive(mine, block, page);
    };
    p.then(done, (e: unknown) => done({ columns: [], rows: [], matched: 0, total: 0, unsaved: 0, editable: false, problem: e instanceof Error ? e.message : String(e) }));
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [key]);

  const need = useCallback((first: number, last: number) => {
    range.current = [first, last];
    const from = Math.floor(first / BLOCK);
    const to = Math.floor(Math.max(first, last - 1) / BLOCK);
    for (const block of [...running.current.keys()]) if (block < from || block > to) drop(block);
    for (let b = from; b <= to; b++) fetchBlock(b);
    setBusy(running.current.size > 0);
  }, [fetchBlock]);

  useEffect(() => {
    need(...range.current);
    // Runs before anything is asked for the next key, and when the tab closes.
    return () => {
      for (const block of [...running.current.keys()]) drop(block);
      gen.current++;
      asked.current = new Set();
    };
  }, [need]);

  const rowAt = (i: number) => state.blocks.get(Math.floor(i / BLOCK))?.[i % BLOCK];
  return { page: state.page, rowAt, need, end: state.end, seen: state.seen, error: state.error, loading: useSlow(busy) };
}

/** True once busy has lasted long enough to be worth saying. */
function useSlow(busy: boolean) {
  const [slow, setSlow] = useState(false);
  useEffect(() => {
    if (!busy) return setSlow(false);
    const timer = setTimeout(() => setSlow(true), SLOW);
    return () => clearTimeout(timer);
  }, [busy]);
  return busy && slow;
}

/**
 * The rows of a table that are near the view, and how many there are. A server
 * does not say that with the rows (total < 0), because counting a large table
 * takes long, so it is asked separately.
 */
export function useRows(api: Api, ref: Ref, query: Omit<Query, "offset" | "limit">, version: number) {
  const view = JSON.stringify([query.where, query.sort, query.desc]);
  const blocks = useBlocks((offset, limit) => api.Rows(ref, { ...query, offset, limit }), JSON.stringify([ref, view, version]), view);
  const { page, end, seen } = blocks;

  const countKey = JSON.stringify([ref, query.where, version]);
  const [counted, setCounted] = useState<{ key: string; n: number | null }>({ key: "", n: null });
  const wanted = !!page && page.total < 0 && !page.problem && end === null;
  useEffect(() => {
    if (!wanted) return;
    let stale = false;
    const p = api.Count(ref, query.where);
    p.then((n) => !stale && setCounted({ key: countKey, n }), () => !stale && setCounted({ key: countKey, n: null }));
    return () => {
      stale = true;
      cancel(p);
    };
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [countKey, wanted]);

  const answered = counted.key === countKey;
  const total = end ?? (answered && counted.n !== null ? Math.max(counted.n, seen) : null);
  // Until it is known, leave room to scroll one block further.
  const count = !page ? 0 : page.total >= 0 ? page.matched : (total ?? seen + BLOCK);
  return { ...blocks, count, total, counting: wanted && !answered };
}
