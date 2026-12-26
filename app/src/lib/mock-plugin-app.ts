// Mock mode's plugin with an app of its own (?pluginapp=1): Acme Pet, off
// until allowed. Its app opens, quits and keeps its switch as the agent's
// would (internal/agent/pluginapps.go); nothing opens on the computer.
import type { PluginAppStatus } from "@berth/plugin";

import { ApiError } from "@/lib/api";
import type { MockPlugin } from "@/lib/mock-marketplace";

const ID = "acme-pet";
const on = typeof window !== "undefined" && new URLSearchParams(window.location.search).has("pluginapp");

const manifest = {
  id: ID,
  name: "Acme Pet",
  version: "1.0.0",
  description: "A pet that naps on your desktop while agents work.",
  main: "main.js",
  app: { name: "Acme Pet", macos: { path: "Acme Pet.app", sha256: "5f70bf18a086007016e948b04aed3b82103a36bea41755b6cddfaf10ace3c6ef" }, events: ["agent.waiting"] },
};
const main = `export default function activate(berth) {
  berth.addCommand({ id: "open", title: "Open Acme Pet", run: () => berth.app.open() });
}
`;

const files: Record<string, string> = { "berth-plugin.json": JSON.stringify(manifest, null, 2), "main.js": main };

export const petPlugins: MockPlugin[] = on
  ? [{ id: ID, name: manifest.name, version: manifest.version, main: "main.js", description: manifest.description, entry: `/v1/plugins/${ID}/main.js`, enabled: false, allowed: undefined, app: { name: manifest.app.name } }]
  : [];

export function petFile(id: string, file: string): Uint8Array | undefined {
  return on && id === ID && files[file] ? new TextEncoder().encode(files[file]) : undefined;
}

let auto = true;
let running: boolean | undefined;

export function pluginAppCall(method: string, path: string, body: unknown, plugins: MockPlugin[], emit: (e: { type: string; data: Record<string, unknown> }) => void): Promise<unknown> | undefined {
  const m = /^\/v1\/plugins\/([^/]+)\/app(\/message)?$/.exec(path);
  if (!m) return undefined;
  const p = plugins.find((x) => x.id === decodeURIComponent(m[1]));
  if (!p?.app) return Promise.resolve({ plugin: m[1], state: "none", auto: false } satisfies PluginAppStatus);
  // It opens with its plugin, and closes with it.
  if (!p.enabled) running = undefined;
  else running ??= auto;
  if (method !== "GET" && !p.enabled) return Promise.reject(new ApiError(`${p.id} is off; turn it on first`, 409, "plugin_off"));
  if (m[2]) return running ? Promise.resolve(undefined) : Promise.reject(new ApiError(`${p.id}'s app is not running`, 409, "app_off"));
  if (method === "PUT") {
    const change = body as { running?: boolean; auto?: boolean };
    auto = change.auto ?? auto;
    running = change.running ?? running;
    setTimeout(() => emit({ type: "plugin.app.changed", data: { plugin: p.id } }), 30);
  }
  return Promise.resolve({ plugin: p.id, name: p.app.name, state: running ? "running" : "off", auto } satisfies PluginAppStatus);
}
