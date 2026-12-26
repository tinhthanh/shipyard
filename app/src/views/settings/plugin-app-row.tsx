// A plugin's own app on this computer, in its row in Settings → Plugins
// (fork): whether it is open, opening or quitting it, and whether it opens
// with Shipyard.

import { useCallback, useEffect, useId, useState } from "react";

import { ErrorText } from "@/components/error-note";
import { Button } from "@/components/ui/button";
import { Switch } from "@/components/ui/switch";
import type { PluginInfo } from "@/lib/api";
import { plainError } from "@/lib/errors";
import { APP_NAME } from "@/lib/platform";
import { pluginAppApi, pluginAppView } from "@/lib/plugin-app";
import { useStore } from "@/lib/store";
import { cn } from "@/lib/utils";
import { useEvent } from "@/plugins/sdk-runtime";
import type { PluginAppStatus } from "@berth/plugin";

export function PluginAppRow({ plugin: p }: { plugin: PluginInfo }) {
  const [state, setState] = useState<PluginAppStatus>();
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string>();
  const label = useId();
  const load = useCallback(async () => {
    const client = useStore.getState().client;
    if (!client) return;
    // An agent older than this has no such answer: then nothing is said.
    setState(await pluginAppApi.status(client, p.id).catch(() => undefined));
  }, [p.id]);
  useEffect(() => void load(), [load, p.allowed]);
  // It opens, closes and fails by itself too.
  useEvent("plugin.app.changed", (e) => {
    if (e.data?.plugin === p.id) void load();
  });
  const set = async (change: { running?: boolean; auto?: boolean }) => {
    const client = useStore.getState().client;
    if (!client) return;
    setBusy(true);
    setError(undefined);
    try {
      setState(await pluginAppApi.set(client, p.id, change));
    } catch (err) {
      setError(plainError(err));
    } finally {
      setBusy(false);
    }
  };
  const view = state && pluginAppView(state);
  if (!state || !view) return null;
  const name = state.name || p.name;
  return (
    <div className="mt-2 space-y-1.5 rounded-md border px-2.5 py-2 text-meta" data-testid={`plugin-app-${p.id}`}>
      <div className="flex items-center gap-2">
        <span className="font-medium">{name}</span>
        <span className={cn("min-w-0 flex-1", view.tone === "error" ? "text-destructive-foreground" : "text-muted-foreground")}>{view.note}</span>
        {view.action && (
          <Button size="xs" variant="outline" loading={busy} onClick={() => void set({ running: view.action === "open" })}>
            {view.action === "open" ? "Open" : "Quit"}
          </Button>
        )}
      </div>
      {state.state !== "unsupported" && (
        <div className="flex items-center gap-2">
          <Switch checked={state.auto} disabled={busy} aria-labelledby={label} onCheckedChange={(auto) => void set({ auto })} />
          <span id={label}>Open {name} with {APP_NAME}</span>
        </div>
      )}
      {error && <ErrorText className="text-destructive-foreground text-meta" text={error} />}
    </div>
  );
}
