// node --experimental-strip-types --test src/lib/plugin-app.test.ts (pnpm test)
import assert from "node:assert/strict";
import { test } from "node:test";

import { appOf, makePluginAppApi, pluginAppView } from "./plugin-app.ts";

const bytes = (v: unknown) => new TextEncoder().encode(JSON.stringify(v));

test("a manifest's app is named, by its bundle when it gives no name", () => {
  assert.equal(appOf(bytes({ app: { name: "Acme Pet", macos: { path: "Pet.app" } } })), "Acme Pet");
  assert.equal(appOf(bytes({ app: { macos: { path: "build/Acme Pet.app" } } })), "Acme Pet");
  assert.equal(appOf(bytes({ app: {} })), "an app");
  assert.equal(appOf(bytes({ name: "Acme" })), undefined);
  assert.equal(appOf(new TextEncoder().encode("not json")), undefined);
});

test("a row offers to quit what is open and to open what isn't", () => {
  const s = { plugin: "acme", auto: true };
  assert.equal(pluginAppView({ ...s, state: "running" })?.action, "quit");
  assert.equal(pluginAppView({ ...s, state: "off" })?.action, "open");
  assert.equal(pluginAppView({ ...s, state: "starting" })?.action, undefined);
  const failed = pluginAppView({ ...s, state: "failed", error: "it stopped by itself" });
  assert.equal(failed?.action, "open");
  assert.match(failed?.note ?? "", /it stopped by itself/);
  assert.equal(pluginAppView({ ...s, state: "none" }), undefined);
});

test("berth.app asks only for its own plugin's app", async () => {
  const calls: unknown[][] = [];
  const client = { laptop: async (...a: unknown[]) => void calls.push(a) };
  const app = makePluginAppApi(client as never, "acme pet");
  await app.open();
  await app.quit();
  await app.send({ trick: "purr" });
  await app.status();
  assert.deepEqual(calls, [
    ["PUT", "/v1/plugins/acme%20pet/app", { running: true }],
    ["PUT", "/v1/plugins/acme%20pet/app", { running: false }],
    ["POST", "/v1/plugins/acme%20pet/app/message", { data: { trick: "purr" } }],
    ["GET", "/v1/plugins/acme%20pet/app"],
  ]);
});
