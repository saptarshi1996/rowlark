// Browsers will not lay out an element much taller than this: Chromium stops at
// 16.7 million pixels, WebKit at 33.5 million (about a million rows). Past it,
// the scrollbar stands for a position in the rows instead of a pixel count.
export const MAX_TALL = 10_000_000;

// This much of each end still scrolls pixel for pixel, so that the first and
// last rows sit exactly where they should.
const EXACT = 100_000;

/** Converts between the scrollbar (top) and the position in the rows (offset). */
export function mapping(full: number, view: number) {
  const tall = Math.min(full, MAX_TALL);
  const scaled = tall < full;
  const bar = tall - view; // as far as the scrollbar goes
  const end = full - view; // as far as the rows go

  function convert(x: number, from: number, to: number) {
    if (!scaled || x <= EXACT) return x;
    if (x >= from - EXACT) return to - (from - x);
    return EXACT + ((x - EXACT) * (to - 2 * EXACT)) / (from - 2 * EXACT);
  }

  return { tall, scaled, offset: (top: number) => convert(top, bar, end), top: (offset: number) => convert(offset, end, bar) };
}
