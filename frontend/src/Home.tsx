import type { Connection, Home as HomeData } from "./types";
import { Badge, Icon, Logo } from "./ui";

interface Props {
  home: HomeData;
  connect: (name: string) => void;
  add: () => void;
  edit: (name: string) => void;
  remove: (name: string) => void;
  shortcuts: () => void;
  github: () => void;
}

export function Home({ home, connect, add, edit, remove, shortcuts, github }: Props) {
  const byName = new Map(home.connections.map((c) => [c.name, c]));
  const identity = (c: Connection) => (
    <>
      <Badge engine={c.engine} />
      <span className="id"><strong>{c.name}</strong><span>{c.address}</span></span>
    </>
  );
  return (
    <div className="welcome">
      <div className="wl">
        <h1><Logo />Rowlark</h1>
        <button className="btn primary" onClick={add}><Icon name="plus" />New connection<kbd>⌘N</kbd></button>
        <div className="about">
          <em>v{home.version}</em>
          <button className="btn quiet" onClick={shortcuts}><Icon name="keys" />Shortcuts</button>
          <button className="btn quiet" onClick={github}><Icon name="code" />GitHub</button>
        </div>
      </div>
      <div className="wr">
        <div className="recent">
          {home.recent.length > 0 && (
            <section aria-label="Recent connections">
              <h2>Recent connections</h2>
              <div className="list">
                {home.recent.map((r, i) => (
                  <div className="card" key={r.name}>
                    <button className="open" onClick={() => connect(r.name)}>
                      {identity(byName.get(r.name)!)}
                      <em>{r.when}</em>
                      <kbd>⌘{i + 1}</kbd>
                    </button>
                  </div>
                ))}
              </div>
            </section>
          )}
          <section aria-label="All connections">
            <h2>All connections</h2>
            {home.connections.length === 0 ? (
              <p className="note">No connections yet.</p>
            ) : (
              <div className="list">
                {home.connections.map((c) => (
                  <div className="card" key={c.name}>
                    <button className="open" onClick={() => connect(c.name)}>{identity(c)}</button>
                    {/* The version and the buttons share one spot: hovering swaps them. */}
                    <span className="end">
                      <span className="meta">{c.server}</span>
                      <span className="acts">
                        <button aria-label={`Edit ${c.name}`} onClick={() => edit(c.name)}>Edit</button>
                        <button aria-label={`Delete ${c.name}`} className="del" onClick={() => remove(c.name)}>Delete</button>
                      </span>
                    </span>
                  </div>
                ))}
              </div>
            )}
          </section>
        </div>
      </div>
    </div>
  );
}
