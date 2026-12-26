// A plugin's own app on this computer (fork): a desktop program its manifest
// names under "app", which the laptop agent opens with Shipyard and closes
// with the plugin (internal/agent/pluginapps.go).

import type { BerthApp, PluginAppStatus } from "@berth/plugin";

import type { Client } from "@/lib/api";

const route = (id: string) => `/v1/plugins/${encodeURIComponent(id)}/app`;

export const pluginAppApi = {
  status: (c: Client, id: string) => c.laptop<PluginAppStatus>("GET", route(id)),
  // running opens or quits it now; auto is whether it opens with Shipyard.
  set: (c: Client, id: string, change: { running?: boolean; auto?: boolean }) => c.laptop<PluginAppStatus>("PUT", route(id), change),
  send: (c: Client, id: string, data: unknown) => c.laptop<void>("POST", `${route(id)}/message`, { data }),
};

// makePluginAppApi is berth.app: bound to the plugin's own id.
export function makePluginAppApi(client: Client, id: string): BerthApp {
  return {
    status: () => pluginAppApi.status(client, id),
    open: () => pluginAppApi.set(client, id, { running: true }),
    quit: () => pluginAppApi.set(client, id, { running: false }),
    send: (data) => pluginAppApi.send(client, id, data),
  };
}

// appOf is the name of the app a manifest carries, or undefined for none.
// The manifest is the one that is hashed, so this is what is allowed.
export function appOf(manifest: Uint8Array): string | undefined {
  try {
    const m = JSON.parse(new TextDecoder().decode(manifest)) as { app?: { name?: unknown; macos?: { path?: unknown } } | null };
    if (!m.app || typeof m.app !== "object") return undefined;
    if (typeof m.app.name === "string" && m.app.name.trim()) return m.app.name;
    const file = typeof m.app.macos?.path === "string" ? m.app.macos.path.split("/").pop() : undefined;
    return file?.replace(/\.app$/, "") || "an app";
  } catch {
    return undefined;
  }
}

// appPower says so before the person allows the plugin.
export function appPower(name: string): string {
  return `Keep its own app, ${name}, open on this computer while the plugin is on`;
}

export interface PluginAppView {
  note: string;
  tone: "muted" | "error";
  action?: "open" | "quit";
}

// pluginAppView is what a plugin's row says of its app, or undefined when
// there is nothing to say: it has none, or none for this computer.
export function pluginAppView(s: PluginAppStatus): PluginAppView | undefined {
  switch (s.state) {
    case "running":
      return { note: "Running", tone: "muted", action: "quit" };
    case "starting":
      return { note: "Opening…", tone: "muted" };
    case "off":
      return { note: "Not running", tone: "muted", action: "open" };
    case "failed":
      return { note: s.error ? `Couldn't stay open: ${s.error}` : "Couldn't stay open", tone: "error", action: "open" };
    case "unsupported":
      return { note: "Not made for this computer", tone: "muted" };
    default:
      return undefined;
  }
}
