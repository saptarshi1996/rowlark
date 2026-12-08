import { current, path, type Space } from "./state";
import { Icon, KindIcon } from "./ui";

/** One tree: database, schema, a folder per kind, objects. */
export function Sidebar({ space, toggle, open }: {
  space: Space;
  toggle: (id: string, db: string) => void;
  open: (db: string, schema: string, kind: string, name: string) => void;
}) {
  const shown = current(space);
  const lines: React.ReactNode[] = [];
  const folder = (id: string, db: string, depth: number, title: string, count?: number, isDB?: boolean) => {
    lines.push(
      <button key={id} className="item" style={{ paddingLeft: 8 + depth * 16 }} aria-expanded={!!space.open[id]} onClick={() => toggle(id, db)}>
        <span className="chev">{space.open[id] ? "▾" : "▸"}</span>
        {isDB && <Icon name="db" />}
        <span className="cut">{title}</span>
        {count !== undefined && <em>{count}</em>}
      </button>,
    );
    return space.open[id];
  };
  // Says why there is nothing under an open line.
  const note = (id: string, depth: number, text: string) =>
    lines.push(<div key={path(id, "note")} className="item hint" style={{ paddingLeft: 40 + depth * 16 }}>{text}</div>);

  for (const d of space.data.databases) {
    if (!folder(path(d.name), d.name, 0, d.name, undefined, true)) continue;
    if (!d.loaded) note(path(d.name), 1, "Loading…");
    // Engines without schemas have only the one unnamed schema, if any.
    else if (d.schemas.every((s) => !s.name && !s.folders.length)) note(path(d.name), 1, "Empty");
    for (const s of d.schemas) {
      // Engines without schemas have no schema level.
      let depth = 1;
      if (s.name) {
        if (!folder(path(d.name, s.name), d.name, 1, s.name)) continue;
        depth = 2;
        if (!s.folders.length) note(path(d.name, s.name), 2, "Empty");
      }
      for (const f of s.folders) {
        if (!folder(path(d.name, s.name, f.kind), d.name, depth, f.kind, f.objects.length)) continue;
        for (const o of f.objects) {
          const on = shown?.name === o.name && shown.kind === f.kind && shown.db === d.name && shown.schema === s.name;
          lines.push(
            <button key={path(d.name, s.name, f.kind, o.name)} className={on ? "item on" : "item"} aria-current={on || undefined}
              style={{ paddingLeft: 30 + depth * 16 }} onClick={() => open(d.name, s.name, f.kind, o.name)}>
              <KindIcon kind={f.kind} />
              <span className="cut">{o.name}</span>
              <em>{o.estimate}</em>
            </button>,
          );
        }
      }
    }
  }
  return <nav className="side" aria-label="Objects"><div className="tree">{lines}</div></nav>;
}
