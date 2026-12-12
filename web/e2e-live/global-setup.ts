import { chromium, type FullConfig } from "@playwright/test";
import { mkdirSync } from "node:fs";
import { dirname } from "node:path";
import { live } from "./env";

export default async function globalSetup(config: FullConfig): Promise<void> {
  const { baseURL, storageState } = config.projects[0].use;
  const statePath = String(storageState);
  mkdirSync(dirname(statePath), { recursive: true });

  const browser = await chromium.launch();
  const page = await browser.newPage({ baseURL });
  await page.goto("/");
  await page.locator("#login-username").fill(live.admin.username);
  await page.locator("input[type=password]").first().fill(live.admin.password);
  await page.keyboard.press("Enter");

  const remindLater = page.getByRole("button", { name: "Remind me later" });
  const addConnection = page.getByRole("button", { name: "Add connection" });
  await remindLater.or(addConnection).first().waitFor();
  if (await remindLater.isVisible()) await remindLater.click();
  await addConnection.waitFor();

  await page.context().storageState({ path: statePath });
  await browser.close();
}
