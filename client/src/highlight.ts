// Colours SQL for the editor. It only tells words apart for the eye: nothing
// here decides what a statement means or whether it may run.

export type Kind = "keyword" | "string" | "number" | "comment" | "name" | "plain";
export interface Token {
  text: string;
  kind: Kind;
}

const keywords = new Set(
  (
    "add all alter analyze and any as asc begin between by case cast check column commit constraint create cross database default " +
    "delete desc distinct drop else end exists explain false foreign from full grant group having if ilike in index inner insert " +
    "intersect into is join key left like limit not null offset on or order outer over partition primary references replace returning " +
    "right rollback schema select set show table temporary then true truncate union unique update use using values view when where " +
    "with"
  ).split(" "),
);

// One pattern per kind, tried in this order at each position. A string or
// comment that is not closed runs to the end, as while it is being typed.
const patterns: [Kind, RegExp][] = [
  ["comment", /--[^\n]*|\/\*[\s\S]*?(?:\*\/|$)/y],
  ["string", /'(?:[^']|'')*(?:'|$)|\$([A-Za-z_]*)\$[\s\S]*?(?:\$\1\$|$)/y],
  ["name", /"(?:[^"]|"")*(?:"|$)|`[^`]*(?:`|$)/y],
  ["number", /\d+(?:\.\d+)?(?:[eE][+-]?\d+)?\b/y],
  ["plain", /[A-Za-z_][\w$]*/y],
  ["plain", /\s+|[\s\S]/y],
];

export function highlight(sql: string): Token[] {
  const out: Token[] = [];
  let at = 0;
  const push = (text: string, kind: Kind) => {
    const last = out[out.length - 1];
    if (last && last.kind === kind) last.text += text;
    else out.push({ text, kind });
  };
  while (at < sql.length) {
    for (const [kind, re] of patterns) {
      re.lastIndex = at;
      const m = re.exec(sql);
      if (!m) continue;
      at += m[0].length;
      push(m[0], kind === "plain" && keywords.has(m[0].toLowerCase()) ? "keyword" : kind);
      break;
    }
  }
  return out;
}
