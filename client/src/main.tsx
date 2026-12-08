import { Browser, Clipboard } from "@wailsio/runtime";
// The data font, built in so that it looks the same on every system. Its licence
// ships with the app (public/JetBrainsMono-OFL.txt).
import "@fontsource-variable/jetbrains-mono/wght.css";
import "@fontsource-variable/jetbrains-mono/wght-italic.css";
import { createRoot } from "react-dom/client";
import { Service } from "../bindings/rowlark/app";
import { App } from "./App";
import "./style.css";
import type { Api, System } from "./types";

const system: System = { copy: (text) => Clipboard.SetText(text), open: (url) => Browser.OpenURL(url) };

createRoot(document.getElementById("root")!).render(<App api={Service as unknown as Api} system={system} />);
