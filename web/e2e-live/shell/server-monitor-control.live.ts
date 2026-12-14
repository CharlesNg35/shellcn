import type { Page } from "@playwright/test";
import { docker, slotLabel } from "../docker";
import { confirmTypedName, expect, grid, main, test } from "../smoke";
import { snapAtWidths, snapOverlay } from "../snap";

// The agent the fixture enrolled for this test: its container is the host the
// server monitor watches, so processes started in it show up in the tables.
function agentContainer(): string {
  const name = docker(
    "ps",
    "--filter",
    `label=${slotLabel}`,
    "--filter",
    "name=-agent-server_monitor-",
    "--format",
    "{{.Names}}",
  )
    .split("\n")
    .filter(Boolean)[0];
  if (!name) throw new Error("no server monitor agent container");
  return name;
}

// The bracket keeps pgrep from matching the shell that runs it.
function hostPid(container: string, marker: string): string | null {
  const pattern = `[${marker[0]}]${marker.slice(1)}`;
  const out = docker(
    "exec",
    container,
    "sh",
    "-c",
    `pgrep -f '${pattern}' || true`,
  );
  return out.split("\n").filter(Boolean)[0] ?? null;
}

async function openTab(page: Page, name: string): Promise<void> {
  await main(page).getByRole("tab", { name, exact: true }).click();
}

async function filterRows(page: Page, text: string): Promise<void> {
  const search = main(page).getByRole("searchbox", { name: "Filter rows" });
  await search.fill(text);
}

test("server monitor: terminate and renice a process the user sees, verified on the host", async ({
  page,
  connectLive,
  issues,
}) => {
  await connectLive("server_monitor");
  const container = agentContainer();
  docker("exec", "-d", container, "sleep", "7771");
  docker("exec", "-d", container, "sleep", "7772");
  const victim = hostPid(container, "sleep 7771");
  const reniced = hostPid(container, "sleep 7772");
  expect(victim).not.toBeNull();
  expect(reniced).not.toBeNull();

  await openTab(page, "Processes");
  await filterRows(page, "sleep");
  const rowOf = (pid: string | null) =>
    grid(page)
      .locator("tbody tr")
      .filter({
        has: page.locator('td[data-col="pid"]', {
          hasText: new RegExp(`^${pid}$`),
        }),
      });
  const row = rowOf(victim);
  await expect(row).toBeVisible({ timeout: 20_000 });
  await expect(grid(page).locator("thead")).toContainText("Nice");
  await snapAtWidths(page, "processes");

  await row.locator('[data-test="row-menu-button"]').click();
  const rowMenu = page.locator('[data-test="grid-row-menu"]');
  await expect(rowMenu.getByRole("menuitem", { name: "Kill" })).toBeVisible();
  await snapOverlay(page, "process-row-menu");
  await rowMenu.getByRole("menuitem", { name: "Terminate" }).click();
  const dialog = page.getByRole("dialog");
  await expect(dialog).toContainText("SIGTERM");
  // Ending someone else's process is privileged: the user types its PID.
  await expect(dialog.locator("label strong")).toHaveText(victim!);
  await snapOverlay(page, "terminate-confirm");
  await confirmTypedName(page);
  await expect(
    page.locator(".shell-toast", { hasText: "Process terminated" }),
  ).toBeVisible();
  await expect
    .poll(() => hostPid(container, "sleep 7771"), { timeout: 10_000 })
    .toBeNull();

  const other = rowOf(reniced);
  await other.locator('[data-test="row-menu-button"]').click();
  await rowMenu.getByRole("menuitem", { name: "Change priority" }).click();
  const form = page.getByRole("dialog");
  const nice = form.getByRole("spinbutton");
  await nice.fill("10");
  await snapOverlay(page, "renice-form");
  await form.getByRole("button", { name: "Change priority" }).click();
  await expect(form).toBeHidden();
  await expect
    .poll(() =>
      docker(
        "exec",
        container,
        "sh",
        "-c",
        `awk '{print $19}' /proc/${reniced}/stat`,
      ),
    )
    .toBe("10");

  // Raising above normal starves the rest of the host: privileged, typed PID.
  // The live agent does not run as root, so the host refuses and says why.
  issues.allow(/status of 403 \(Forbidden\)/);
  await other.locator('[data-test="row-menu-button"]').click();
  await rowMenu.getByRole("menuitem", { name: "Raise above normal" }).click();
  const raise = page.getByRole("dialog");
  await raise.getByRole("spinbutton").fill("-5");
  await expect(raise.locator("label strong")).toHaveText(reniced!);
  await snapOverlay(page, "raise-priority-confirm");
  await raise.getByRole("textbox").last().fill(reniced!);
  await raise.getByRole("button", { name: "Raise above normal" }).click();
  await expect(raise).toContainText("run the agent as root");
  await snapOverlay(page, "raise-priority-refused");
  await raise.getByRole("button", { name: "Cancel" }).click();
  expect(
    docker(
      "exec",
      container,
      "sh",
      "-c",
      `awk '{print $19}' /proc/${reniced}/stat`,
    ),
  ).toBe("10");
});

test("server monitor: every host view reads like a monitoring tool", async ({
  page,
  connectLive,
}) => {
  await connectLive("server_monitor");
  for (const [tab, header] of [
    ["Filesystems", "Status"],
    ["Drives", "SMART"],
    ["Disk IO", "Read/s"],
    ["Interfaces", "In/s"],
    ["Sensors", "Status"],
    ["Services", "Startup"],
  ] as const) {
    await openTab(page, tab);
    await expect(
      main(page).getByText(header, { exact: true }).first(),
    ).toBeVisible({
      timeout: 20_000,
    });
    await snapAtWidths(page, tab.toLowerCase().replace(/\s+/g, "-"));
  }

  await openTab(page, "Interfaces");
  const lo = grid(page)
    .locator("tbody tr")
    .filter({ has: page.locator('td[data-col="name"]', { hasText: /^lo$/ }) });
  await expect(lo.first().locator('td[data-col="recvRate"]')).toHaveText(/\d/);

  await openTab(page, "System");
  await expect(
    main(page).getByText("Logical cores", { exact: true }),
  ).toBeVisible();
  await expect(
    main(page)
      .getByText(/^v?\d+\.\d+\.\d+/)
      .first(),
  ).toBeVisible();
  await snapAtWidths(page, "system");
});
