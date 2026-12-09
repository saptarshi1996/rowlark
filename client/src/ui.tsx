// Small pieces used on every screen.
import type { ReactNode } from "react";

// Our own line icons, drawn on a 16×16 grid.
const shapes = {
  table: <><rect x="2" y="3" width="12" height="10" rx="1.5" /><path d="M2 6.5h12M6.5 6.5V13" /></>,
  search: <><circle cx="7" cy="7" r="4.5" /><path d="m10.5 10.5 3 3" /></>,
  db: <><ellipse cx="8" cy="4" rx="5" ry="2" /><path d="M3 4v8c0 1.1 2.2 2 5 2s5-.9 5-2V4M3 8c0 1.1 2.2 2 5 2s5-.9 5-2" /></>,
  plus: <path d="M8 3v10M3 8h10" />,
  back: <path d="M10 3 5 8l5 5" />,
  filter: <path d="M2.5 3.5h11L9.5 8.5V13l-3-1.5v-3z" />,
  eye: <><path d="M1.5 8s2.4-4.2 6.5-4.2S14.5 8 14.5 8 12.1 12.2 8 12.2 1.5 8 1.5 8z" /><circle cx="8" cy="8" r="2" /></>,
  eyeOff: <><path d="M1.5 8s2.4-4.2 6.5-4.2S14.5 8 14.5 8 12.1 12.2 8 12.2 1.5 8 1.5 8z" /><circle cx="8" cy="8" r="2" /><path d="m3 13 10-10" /></>,
  view: <><path d="M1.5 8C4 3.5 12 3.5 14.5 8C12 12.5 4 12.5 1.5 8z" /><circle cx="8" cy="8" r="2" /></>,
  func: <path d="M10.5 2.5c-2 0-2.3 1.5-2.5 3L7 11c-.3 1.6-.8 2.5-2.5 2.5M5 6.5h6" />,
  list: <path d="M5.5 4h8M5.5 8h8M5.5 12h8M2.5 4h.1M2.5 8h.1M2.5 12h.1" />,
  keys: <><rect x="1.5" y="4" width="13" height="8" rx="1.5" /><path d="M4 6.5h.1M8 6.5h.1M12 6.5h.1M5 9.5h6" /></>,
  code: <path d="M6 4.5 2.5 8 6 11.5M10 4.5 13.5 8 10 11.5" />,
  key: <><circle cx="5" cy="8" r="2.5" /><path d="M7.5 8H14M12 8v2.5M14.5 8v2" /></>,
};

export const Icon = ({ name }: { name: keyof typeof shapes }) => (
  <svg viewBox="0 0 16 16" aria-hidden="true">{shapes[name]}</svg>
);

/** Our mark: a lark whose tail is three rows. The same drawing as assets/icon.svg. */
export const Logo = () => (
  <svg className="logo" viewBox="0 0 100 100" aria-hidden="true">
    <rect className="tile" width="100" height="100" rx="23" />
    <g className="lark" transform="translate(-1 3)">
      <path d="M44 50C44 35 54 28 63 28L62 18L71 27C77 30 80 35 80 40C80 62 66 76 46 76L44 76Z" />
      <path d="M79 36L92 41L79 47Z" />
      <rect x="18" y="48" width="30" height="8" rx="4" />
      <rect x="10" y="58" width="38" height="8" rx="4" />
      <rect x="22" y="68" width="30" height="8" rx="4" />
      <circle className="tile" cx="68" cy="40" r="3.5" />
    </g>
  </svg>
);

const kindIcons: Record<string, keyof typeof shapes> = {
  Tables: "table", Views: "view", "Materialized views": "view", Functions: "func", Procedures: "func", Sequences: "list", Types: "list",
};

export const KindIcon = ({ kind }: { kind: string }) => <Icon name={kindIcons[kind] ?? "table"} />;

// Our own letters and colours, not vendor logos.
const badges: Record<string, [string, string]> = { PostgreSQL: ["Pg", "pg"], MySQL: ["My", "my"], MariaDB: ["Ma", "ma"] };

export function Badge({ engine }: { engine: string }) {
  const [letters, color] = badges[engine] ?? ["?", "pg"];
  return <span className={`badge ${color}`} aria-hidden="true">{letters}</span>;
}

export function Segment({ names, current, pick }: { names: string[]; current: string; pick: (name: string) => void }) {
  return (
    <span className="seg">
      {names.map((n) => (
        <button key={n} aria-pressed={n === current} onClick={() => pick(n)}>{n}</button>
      ))}
    </span>
  );
}

/** Fills the space where rows would be, saying why there are none. */
export function Nothing({ title, children }: { title: string; children?: ReactNode }) {
  return (
    <div className="nothing">
      <Icon name="table" />
      <strong>{title}</strong>
      {children}
    </div>
  );
}

/** A dialog over a dimmed window. */
export function Dialog({ title, note, small, children, foot }: {
  title: string; note?: string; small?: boolean; children: ReactNode; foot: ReactNode;
}) {
  return (
    <div className="veil">
      <div className={small ? "dlg small" : "dlg"} role="dialog" aria-modal="true" aria-label={title}>
        <div className="dh">{title}{note && <span>{note}</span>}</div>
        <div className="db">{children}</div>
        <div className="df">{foot}</div>
      </div>
    </div>
  );
}

export const plural = (n: number, word: string) => `${n} ${word}${n === 1 ? "" : "s"}`;
