import { expect, mockOnly, test } from "./fixtures";
import { closeSheet, openPlugin, pluginItem } from "./plugin-store";

// A plugin with an app of its own on this computer (src/lib/mock-plugin-app.ts,
// ?pluginapp=1): the consent dialog says it will be opened, its row opens and
// quits it and holds the switch for opening it with Shipyard, and berth.app
// opens it from ⌘K.
test("a plugin's own app is announced, opened with the plugin, quit and opened again", async ({ app, page }) => {
  mockOnly();
  await app.open({ params: { pluginapp: "1" } });
  const section = await app.openSettings("plugins");
  let row = await openPlugin(page, section, "acme-pet");
  await expect(page.getByTestId("plugin-app-acme-pet")).toHaveCount(0);

  await row.getByRole("switch", { name: "Turn on Acme Pet" }).click();
  await expect(page.getByTestId("consent-app")).toHaveText("Keep its own app, Acme Pet, open on this computer while the plugin is on");
  await page.getByRole("button", { name: "Allow and turn on" }).click();

  row = await openPlugin(page, section, "acme-pet");
  const pet = row.getByTestId("plugin-app-acme-pet");
  await expect(pet).toContainText("Running");
  await pet.getByRole("button", { name: "Quit", exact: true }).click();
  await expect(pet).toContainText("Not running");

  const auto = pet.getByRole("switch", { name: /^Open Acme Pet with / });
  await expect(auto).toBeChecked();
  await auto.click();
  await expect(auto).not.toBeChecked();
  await expect(pet).toContainText("Not running");

  // Its plugin's own command, while the row is closed.
  await closeSheet(page);
  await page.keyboard.press("ControlOrMeta+k");
  await page.keyboard.type("Open Acme Pet");
  await page.getByRole("option", { name: /Open Acme Pet/ }).first().click();
  await openPlugin(page, section, "acme-pet");
  await expect(pet.getByRole("button", { name: "Quit", exact: true })).toBeVisible();
  await expect(pluginItem(section, "acme-pet")).toHaveCount(1);
});
