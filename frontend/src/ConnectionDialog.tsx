// New and edit connection.
import { useState } from "react";
import type { Api, Form } from "./types";
import { Badge, Dialog, Icon } from "./ui";

const engines = ["PostgreSQL", "MySQL", "MariaDB"];
const tlsNames = ["Off", "Prefer", "Require", "Verify CA", "Verify full"];
const port = (engine: string) => (engine === "PostgreSQL" ? "5432" : "3306");

export const blankForm: Form = {
  engine: "PostgreSQL", name: "", host: "127.0.0.1", port: "5432", user: "", password: "", database: "", tls: "",
  caCert: "", clientCert: "", clientKey: "",
};

// Shown while no mode is chosen. Go applies the same rule.
const guessTLS = (host: string) => (/^(localhost|127(\.\d+){3}|::1)$/.test(host.trim()) ? "Off" : "Verify full");

interface Props {
  api: Api;
  old: string; // "" for a new connection
  initial: Form;
  cancel: () => void;
  saved: (name: string, connect: boolean) => void;
}

export function ConnectionDialog({ api, old, initial, cancel, saved }: Props) {
  const [form, setForm] = useState(initial);
  const [step, setStep] = useState(old ? 2 : 1);
  const [url, setUrl] = useState<string | null>(null);
  const [result, setResult] = useState<{ text: string; tone: "" | "ok" | "bad" }>({ text: "", tone: "" });

  const [shown, setShown] = useState(false); // is the password readable?
  // The saved password, while it is on screen. It is kept apart from the form,
  // so that looking at it is not the same as typing it in.
  const [stored, setStored] = useState("");

  const set = (patch: Partial<Form>) => setForm((f) => ({ ...f, ...patch }));
  const failed = (e: unknown) => setResult({ text: message(e), tone: "bad" });
  const status = result.text && <div role="status" className={`result ${result.tone}`}>{result.text}</div>;

  function paste(raw: string) {
    setUrl(raw);
    set({ caCert: "", clientCert: "", clientKey: "" });
    if (!raw) return setResult({ text: "", tone: "" });
    api.FromURL(raw).then((f) => {
      setForm((now) => ({ ...f, name: now.name }));
      setResult({ text: "", tone: "" });
    }, failed);
  }

  function reveal() {
    setShown(!shown);
    setStored("");
    if (shown || !old || form.password) return;
    api.Password(old).then((p) => {
      setStored(p);
      if (!p) setResult({ text: "No password is saved for this connection.", tone: "" });
    }, failed);
  }

  function test() {
    setResult({ text: "Testing…", tone: "" });
    api.Test(old, form).then(() => setResult({ text: "● Connected", tone: "ok" }), failed);
  }

  const save = (connect: boolean) => api.Save(old, form).then((name) => saved(name, connect), failed);

  if (step === 1) {
    return (
      <Dialog title="New connection" note="Choose a database" foot={
        <>
          <button className="btn quiet" onClick={() => setUrl("")}>Import from URL</button>
          <span className="sp" />
          <button className="btn" onClick={cancel}>Cancel</button>
          <button className="btn primary" onClick={() => setStep(2)}>Continue</button>
        </>
      }>
        <div className="tiles">
          {engines.map((e) => (
            <button key={e} className="tile" aria-pressed={e === form.engine} onClick={() => set({ engine: e, port: port(e) })}>
              <Badge engine={e} />{e}
            </button>
          ))}
        </div>
        {url !== null && (
          <input className="in" aria-label="URL" autoFocus value={url} spellCheck={false}
            placeholder="postgres://user:password@host:5432/database" onChange={(e) => paste(e.target.value)} />
        )}
        {status}
      </Dialog>
    );
  }

  const field = (label: string, key: "name" | "host" | "user" | "password" | "database", extra: object = {}) => (
    <input className="in" aria-label={label} value={form[key]} spellCheck={false} autoCapitalize="off" autoCorrect="off"
      onChange={(e) => set({ [key]: e.target.value })} {...extra} />
  );
  const row = (label: string, body: React.ReactNode) => <div className="row"><label>{label}</label>{body}</div>;

  return (
    <Dialog
      title={old ? "Edit connection" : `New ${form.engine} connection`}
      note="The password is kept in your Keychain"
      foot={
        <>
          {!old && <button className="btn quiet" onClick={() => setStep(1)}>Back</button>}
          <span className="sp" />
          {old && <button className="btn" onClick={cancel}>Cancel</button>}
          <button className="btn" onClick={test}>Test</button>
          <button className={old ? "btn primary" : "btn"} onClick={() => void save(false)}>Save</button>
          {!old && <button className="btn primary" onClick={() => void save(true)}>Connect</button>}
        </>
      }>
      {row("Name", field("Name", "name", { placeholder: `Local ${form.engine}`, autoFocus: true }))}
      {row("Host", (
        <div className="two">
          {field("Host", "host", { placeholder: "db.example.com" })}
          <span className="muted">Port</span>
          <input className="in port" aria-label="Port" value={form.port} onChange={(e) => set({ port: e.target.value })} />
        </div>
      ))}
      {row("User", field("User", "user"))}
      {row("Password", (
        <div className="secret">
          {field("Password", "password", {
            type: shown ? "text" : "password",
            placeholder: old ? "Unchanged" : "",
            value: form.password || stored,
            onChange: (e: React.ChangeEvent<HTMLInputElement>) => { setStored(""); set({ password: e.target.value }); },
          })}
          <button type="button" aria-label={shown ? "Hide password" : "Show password"} onClick={reveal}>
            <Icon name={shown ? "eyeOff" : "eye"} />
          </button>
        </div>
      ))}
      {row("Database", field("Database", "database"))}
      {row("TLS", (
        <span className="pick">
          <select className="in" aria-label="TLS" value={form.tls || guessTLS(form.host)} onChange={(e) => set({ tls: e.target.value })}>
            {tlsNames.map((n) => <option key={n}>{n}</option>)}
          </select>
        </span>
      ))}
      <div className="hint">Off for this Mac. Remote hosts start at Verify full.{status}</div>
    </Dialog>
  );
}

/** The text of an error from Go, as plain text. */
export const message = (e: unknown) => (e instanceof Error ? e.message : String(e));
