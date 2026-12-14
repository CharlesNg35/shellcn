import { spawn, type ChildProcess } from "node:child_process";
import { mkdirSync } from "node:fs";
import type { Locator, Page } from "@playwright/test";
import { docker, targetContainer } from "../docker";
import { live } from "../env";
import { snap, snapOverlay } from "../snap";
import { expect, grid, main, openTreeItem, test } from "../smoke";

interface Victim {
  proc: ChildProcess;
  output: () => string;
  exited: Promise<number | null>;
}

// Runs a long statement inside the target container so the kill is proven on
// the server side: the client process reports what the server did to it.
function victim(service: string, args: string[]): Victim {
  const proc = spawn("docker", ["exec", targetContainer(service), ...args]);
  let out = "";
  proc.stdout.on("data", (d) => (out += d));
  proc.stderr.on("data", (d) => (out += d));
  const exited = new Promise<number | null>((resolve) =>
    proc.on("exit", (code) => resolve(code)),
  );
  return { proc, output: () => out, exited };
}

const shots = `${live.root}/tmp/screens/actions-backend`;
mkdirSync(shots, { recursive: true });

function pgSleep(marker: string): Victim {
  return victim("postgres", [
    "psql",
    "-U",
    "postgres",
    "-d",
    "shop",
    "-c",
    `SELECT pg_sleep(300) /* ${marker} */`,
  ]);
}

function mysqlSleep(marker: string): Victim {
  return victim("mysql", [
    "mysql",
    "-uroot",
    "-pmy-pass",
    "-e",
    `SELECT SLEEP(300) /* ${marker} */`,
  ]);
}

function row(page: Page, text: string) {
  return grid(page).getByRole("row").filter({ hasText: text }).first();
}

async function runSelectionAction(
  page: Page,
  text: string,
  action: string,
  phrase?: string,
): Promise<void> {
  await row(page, text).getByRole("checkbox").check();
  await main(page).getByRole("button", { name: action }).click();
  const dialog = page.getByRole("dialog", { name: action });
  await expect(dialog).toBeVisible();
  if (phrase) await typeConfirmation(dialog, phrase);
  else await expect(dialog.locator("label strong")).toHaveCount(0);
  await dialog.getByRole("button", { name: action, exact: true }).click();
  await expect(dialog).toBeHidden({ timeout: 15_000 });
}

// The dialog must ask for the victim's own id (read from the server, not the
// UI), named in its title; typing it is what enables the signal.
async function typeConfirmation(
  dialog: Locator,
  phrase: string,
): Promise<void> {
  await expect(dialog.locator("label strong")).toHaveText(phrase);
  await expect(dialog).toHaveAccessibleName(new RegExp(`\\b${phrase}\\b`));
  await dialog.getByRole("textbox").last().fill(phrase);
}

// The server-side id of the backend (postgres pid) or thread (mysql id)
// running the statement tagged with marker.
function serverId(service: "postgres" | "mysql", marker: string): string {
  const id =
    service === "postgres"
      ? docker(
          "exec",
          targetContainer("postgres"),
          "psql",
          "-U",
          "postgres",
          "-d",
          "shop",
          "-tAc",
          `SELECT pid FROM pg_stat_activity WHERE query LIKE '%/* ${marker} */%' AND pid <> pg_backend_pid()`,
        )
      : docker(
          "exec",
          targetContainer("mysql"),
          "mysql",
          "-uroot",
          "-pmy-pass",
          "-N",
          "-e",
          `SELECT ID FROM information_schema.PROCESSLIST WHERE INFO LIKE '%/* ${marker} */%' AND ID <> CONNECTION_ID()`,
        );
  const ids = id.split("\n").filter((l) => /^\d+$/.test(l.trim()));
  expect(ids, `one ${service} backend runs ${marker}`).toHaveLength(1);
  return ids[0].trim();
}

async function openActivity(page: Page, tab: string): Promise<void> {
  await openTreeItem(page, "Server activity");
  await main(page).getByRole("tab", { name: tab }).click();
}

// Killing the docker exec client leaves its statement running server-side, so
// leftovers are ended on the server; only statements tagged "/* live-" match.
function reapServerSide(): void {
  docker(
    "exec",
    targetContainer("postgres"),
    "psql",
    "-U",
    "postgres",
    "-d",
    "shop",
    "-tAc",
    "SELECT count(pg_terminate_backend(pid)) FROM pg_stat_activity WHERE query LIKE '%/* live-%' AND pid <> pg_backend_pid()",
  );
  const ids = docker(
    "exec",
    targetContainer("mysql"),
    "mysql",
    "-uroot",
    "-pmy-pass",
    "-N",
    "-e",
    "SELECT ID FROM information_schema.PROCESSLIST WHERE INFO LIKE '%/* live-%' AND ID <> CONNECTION_ID()",
  )
    .split("\n")
    .filter((id) => /^\d+$/.test(id.trim()));
  for (const id of ids) {
    try {
      docker(
        "exec",
        targetContainer("mysql"),
        "mysql",
        "-uroot",
        "-pmy-pass",
        "-e",
        `KILL ${id.trim()}`,
      );
    } catch {
      // Already gone.
    }
  }
}

test.afterEach(() => {
  for (const p of running.splice(0)) p.proc.kill();
  reapServerSide();
});
const running: Victim[] = [];

test("postgresql activity: a numeric header sorts numerically both ways", async ({
  page,
  connectLive,
}) => {
  running.push(pgSleep("live-sort-a"), pgSleep("live-sort-b"));
  await connectLive("postgresql-writable");
  await openActivity(page, "Sessions");
  await expect(row(page, "live-sort-b")).toBeVisible({ timeout: 20_000 });
  const table = grid(page);
  const header = table.locator('th[data-col-head="pid"]');
  const pids = async () =>
    (await table.locator('tbody td[data-col="pid"]').allTextContents()).map(
      (t) => Number(t.replace(/\D/g, "")),
    );
  const sorted = (desc: boolean) => async () => {
    const got = await pids();
    const want = [...got].sort((a, b) => (desc ? b - a : a - b));
    return got.length > 1 && got.every((v, i) => v === want[i]);
  };
  const label = header.getByText("PID", { exact: true });
  await label.click();
  await expect(header).toHaveAttribute("aria-sort", "ascending");
  await expect.poll(sorted(false)).toBe(true);
  await label.click();
  await expect(header).toHaveAttribute("aria-sort", "descending");
  await expect.poll(sorted(true)).toBe(true);
});

test("postgresql activity: cancel and terminate reach the server", async ({
  page,
  connectLive,
}) => {
  const cancelMe = pgSleep("live-cancel-me");
  const killMe = pgSleep("live-terminate-me");
  running.push(cancelMe, killMe);
  await connectLive("postgresql-writable");
  await openActivity(page, "Sessions");
  await expect(row(page, "live-cancel-me")).toBeVisible({ timeout: 20_000 });
  await expect(row(page, "live-terminate-me")).toBeVisible();
  await snap(page, "pg-active-sessions");

  await runSelectionAction(page, "live-cancel-me", "Cancel query");
  expect(await cancelMe.exited).not.toBe(0);
  expect(cancelMe.output()).toContain(
    "canceling statement due to user request",
  );

  await row(page, "live-terminate-me").click();
  await expect(main(page).getByRole("tab", { name: "Overview" })).toBeVisible();
  await expect(main(page).getByText("live-terminate-me").first()).toBeVisible();
  await snap(page, "pg-session-detail");
  await main(page).getByRole("button", { name: "Terminate session" }).click();
  const dialog = page.getByRole("dialog", { name: "Terminate session" });
  await expect(dialog).toBeVisible();
  await expect(dialog).toContainText(
    "The backend is killed, its open transaction is rolled back and the client is disconnected.",
  );
  await page.screenshot({
    path: `${live.root}/tmp/screens/plugin-depth/pg-terminate-confirm.png`,
  });
  await expect(
    dialog.getByRole("button", { name: "Terminate session", exact: true }),
  ).toBeDisabled();
  await typeConfirmation(dialog, serverId("postgres", "live-terminate-me"));
  await dialog
    .getByRole("button", { name: "Terminate session", exact: true })
    .click();
  expect(await killMe.exited).not.toBe(0);
  expect(killMe.output()).toMatch(
    /terminating connection due to administrator command|server closed the connection/,
  );

  await openActivity(page, "Summary");
  await expect(main(page).getByText(/\d+ sessions, max \d+/)).toBeVisible();
  await snap(page, "pg-activity-summary");

  await openTreeItem(page, "Roles");
  await expect(row(page, "postgres")).toBeVisible();
  await snap(page, "pg-roles");
  await row(page, "postgres").click();
  await expect(main(page).getByText("Superuser").first()).toBeVisible();
  await main(page).getByRole("tab", { name: "Database privileges" }).click();
  await expect(row(page, "shop")).toBeVisible();
  await snap(page, "pg-role-database-privileges");
});

test("postgresql activity: blocking chain names the blocker", async ({
  page,
  connectLive,
}) => {
  const holder = victim("postgres", [
    "psql",
    "-U",
    "postgres",
    "-d",
    "shop",
    "-c",
    "BEGIN; LOCK TABLE customers IN ACCESS EXCLUSIVE MODE; SELECT pg_sleep(300) /* live-holder */;",
  ]);
  await expect
    .poll(() =>
      docker(
        "exec",
        targetContainer("postgres"),
        "psql",
        "-U",
        "postgres",
        "-d",
        "shop",
        "-tAc",
        "SELECT count(*) FROM pg_stat_activity WHERE query LIKE '%live-holder%' AND state = 'active' AND pid <> pg_backend_pid()",
      ),
    )
    .toBe("1");
  const waiter = victim("postgres", [
    "psql",
    "-U",
    "postgres",
    "-d",
    "shop",
    "-c",
    "SELECT count(*) /* live-waiter */ FROM customers",
  ]);
  const secondWaiter = victim("postgres", [
    "psql",
    "-U",
    "postgres",
    "-d",
    "shop",
    "-c",
    "SELECT count(*) /* live-second-waiter */ FROM customers",
  ]);
  running.push(holder, waiter, secondWaiter);
  await connectLive("postgresql-writable");
  await openActivity(page, "Blocking");
  const blocker = grid(page)
    .getByRole("row")
    .filter({ hasText: "live-holder" });
  await expect(blocker).toHaveCount(1, { timeout: 20_000 });
  await expect(blocker).toContainText(/\d+, \d+/, { timeout: 20_000 });
  await snap(page, "pg-blocking");
  await runSelectionAction(
    page,
    "live-holder",
    "Terminate session",
    serverId("postgres", "live-holder"),
  );
  expect(await holder.exited).not.toBe(0);
  expect(await waiter.exited).toBe(0);
  expect(await secondWaiter.exited).toBe(0);
});

// One target ending on its own between selection and confirm must not stop
// the others: every target runs, the toast says how many succeeded, and the
// details name the one that failed with the server's reason.
test("postgresql activity: a bulk terminate runs every target and reports each failure", async ({
  page,
  connectLive,
  issues,
}) => {
  issues.allow(/status of 404 \(Not Found\)/);
  const markers = ["live-bulk-a", "live-bulk-b", "live-bulk-c"];
  const victims = markers.map((m) => pgSleep(m));
  running.push(...victims);
  await connectLive("postgresql-writable");
  await openActivity(page, "Sessions");
  for (const m of markers) {
    await expect(row(page, m)).toBeVisible({ timeout: 20_000 });
    await row(page, m).getByRole("checkbox").check();
  }
  await expect(main(page).getByText("3 selected")).toBeVisible();
  const ids = markers.map((m) => serverId("postgres", m));
  const goneId = ids[1];

  await main(page).getByRole("button", { name: "Terminate session" }).click();
  const dialog = page.getByRole("dialog", { name: "Terminate 3 sessions" });
  await expect(dialog).toBeVisible();
  const listed = dialog.getByRole("list", { name: "Selected items" });
  for (const id of ids) await expect(listed).toContainText(id);
  await expect(dialog).toContainText("Terminate 3 sessions?");
  await expect(dialog).not.toContainText("(s)");
  await expect(dialog).toContainText("Enter the number of selected sessions.");
  await expect(
    dialog.getByRole("button", { name: "Terminate 3 sessions" }),
  ).toBeDisabled();
  await page.screenshot({ path: `${shots}/bulk-01-confirm-names-targets.png` });

  docker(
    "exec",
    targetContainer("postgres"),
    "psql",
    "-U",
    "postgres",
    "-tAc",
    `SELECT pg_terminate_backend(${goneId})`,
  );
  await typeConfirmation(dialog, "3");
  await dialog.getByRole("button", { name: "Terminate 3 sessions" }).click();

  const toast = page.getByRole("alert").filter({ hasText: "2 of 3 succeeded" });
  await expect(toast).toBeVisible({ timeout: 20_000 });
  await page.screenshot({ path: `${shots}/bulk-02-partial-toast.png` });
  expect(await victims[0].exited).not.toBe(0);
  expect(await victims[2].exited).not.toBe(0);

  await toast.getByRole("button", { name: "View details" }).click();
  const details = page.getByRole("dialog", {
    name: "Terminate 3 sessions: 2 of 3 succeeded",
  });
  await expect(details).toBeVisible();
  await expect(details.getByRole("columnheader").first()).toHaveText("Session");
  const failed = details.getByRole("row").filter({ hasText: goneId });
  await expect(failed).toContainText("Not found");
  await expect(failed).toContainText(
    `Session ${goneId} has already ended or cannot be signalled.`,
  );
  await expect(failed).not.toContainText("not found:");
  await expect(details.getByText("Succeeded", { exact: true })).toHaveCount(2);
  await page.screenshot({ path: `${shots}/bulk-03-details.png` });
  await details.getByRole("button", { name: "Done" }).click();
  await expect(details).toBeHidden();
});

test("postgresql activity: a read-only connection offers no signals", async ({
  page,
  connectLive,
}) => {
  const sleeper = pgSleep("live-read-only");
  running.push(sleeper);
  await connectLive("postgresql");
  await openActivity(page, "Sessions");
  await row(page, "live-read-only").getByRole("checkbox").check();
  await expect(main(page).getByText("1 selected")).toBeVisible();
  await expect(
    main(page).getByRole("button", { name: "Cancel query" }),
  ).toHaveCount(0);
  await expect(
    main(page).getByRole("button", { name: "Terminate session" }),
  ).toHaveCount(0);
  await snap(page, "pg-read-only-selection");
  expect(sleeper.proc.exitCode).toBeNull();
});

function shopSql(sql: string): string {
  return docker(
    "exec",
    targetContainer("postgres"),
    "psql",
    "-U",
    "postgres",
    "-d",
    "shop",
    "-tAc",
    sql,
  ).trim();
}

// The table is committed first: a prepared transaction that created it would
// hold its catalog lock until resolved and block the next prepare.
function prepareLive(gid: string): void {
  shopSql("CREATE TABLE IF NOT EXISTS live_prepared (gid text)");
  shopSql(
    `BEGIN; INSERT INTO live_prepared VALUES ('${gid}'); PREPARE TRANSACTION '${gid}'`,
  );
}

test("postgresql activity: a prepared transaction is committed or rolled back from the Prepared tab", async ({
  page,
  connectLive,
}) => {
  shopSql("DROP TABLE IF EXISTS live_prepared");
  prepareLive("live-prep-commit");
  prepareLive("live-prep-rollback");
  try {
    await connectLive("postgresql-writable");
    await openActivity(page, "Prepared");
    await expect(row(page, "live-prep-commit")).toBeVisible({
      timeout: 20_000,
    });
    await expect(row(page, "live-prep-rollback")).toContainText("shop");
    await snap(page, "pg-prepared-transactions");

    await row(page, "live-prep-commit").getByRole("checkbox").check();
    await main(page).getByRole("button", { name: "Commit" }).click();
    const dialog = page.getByRole("dialog", { name: "Commit" });
    await expect(dialog).toContainText(
      "Its changes become permanent and the locks it holds are released.",
    );
    await expect(
      dialog.getByRole("button", { name: "Commit", exact: true }),
    ).toBeDisabled();
    await snapOverlay(page, "pg-prepared-commit-confirm");
    await typeConfirmation(dialog, "live-prep-commit");
    await dialog.getByRole("button", { name: "Commit", exact: true }).click();
    await expect(dialog).toBeHidden({ timeout: 15_000 });
    await expect(
      page.getByText("Prepared transaction committed"),
    ).toBeVisible();
    await expect(row(page, "live-prep-commit")).toHaveCount(0);
    await expect
      .poll(async () => (await page.request.get("/api/audit/me")).text(), {
        message:
          "the commit's audit row carries the typed gid and the database",
      })
      .toContain('"confirmed":"live-prep-commit"');
    expect(await (await page.request.get("/api/audit/me")).text()).toContain(
      '"database":"shop"',
    );

    await runSelectionAction(
      page,
      "live-prep-rollback",
      "Roll back",
      "live-prep-rollback",
    );
    await expect(row(page, "live-prep-rollback")).toHaveCount(0);
    await expect(
      main(page).getByText(/No prepared transactions/),
    ).toBeVisible();
    expect(shopSql("SELECT string_agg(gid, ',') FROM live_prepared")).toBe(
      "live-prep-commit",
    );
    expect(
      shopSql(
        "SELECT count(*) FROM pg_prepared_xacts WHERE gid LIKE 'live-prep-%'",
      ),
    ).toBe("0");
  } finally {
    for (const gid of shopSql(
      "SELECT gid FROM pg_prepared_xacts WHERE gid LIKE 'live-prep-%'",
    ).split("\n")) {
      if (gid) shopSql(`ROLLBACK PREPARED '${gid}'`);
    }
    shopSql("DROP TABLE IF EXISTS live_prepared");
  }
});

test("postgresql activity: a read-only connection cannot resolve a prepared transaction", async ({
  page,
  connectLive,
}) => {
  prepareLive("live-prep-read-only");
  try {
    await connectLive("postgresql");
    await openActivity(page, "Prepared");
    await row(page, "live-prep-read-only").getByRole("checkbox").check();
    await expect(main(page).getByText("1 selected")).toBeVisible();
    await expect(
      main(page).getByRole("button", { name: "Commit" }),
    ).toHaveCount(0);
    await expect(
      main(page).getByRole("button", { name: "Roll back" }),
    ).toHaveCount(0);
  } finally {
    shopSql("ROLLBACK PREPARED 'live-prep-read-only'");
    shopSql("DROP TABLE IF EXISTS live_prepared");
  }
});

test("mysql activity: kill query and kill connection reach the server", async ({
  page,
  connectLive,
}) => {
  const queryVictim = mysqlSleep("live-kill-query");
  const connVictim = mysqlSleep("live-kill-conn");
  running.push(queryVictim, connVictim);
  await connectLive("mysql-writable");
  await openActivity(page, "Processlist");
  await expect(row(page, "live-kill-query")).toBeVisible({ timeout: 20_000 });
  await expect(row(page, "live-kill-conn")).toBeVisible();
  await snap(page, "mysql-active-threads");

  await runSelectionAction(page, "live-kill-query", "Kill query");
  expect(await queryVictim.exited).toBe(0);
  expect(queryVictim.output()).toMatch(/\b1\b/);

  await runSelectionAction(
    page,
    "live-kill-conn",
    "Kill connection",
    serverId("mysql", "live-kill-conn"),
  );
  expect(await connVictim.exited).not.toBe(0);
  expect(connVictim.output()).toMatch(/Lost connection|server has gone away/);

  await main(page).getByRole("switch", { name: "Hide sleeping" }).click();
  await expect(
    grid(page)
      .getByRole("row")
      .filter({ hasText: /Sleep|Daemon/ })
      .first(),
  ).toBeVisible();
  await snap(page, "mysql-processlist");
  await main(page).getByRole("tab", { name: "Summary" }).click();
  await expect(main(page).getByText(/\d+ connected, max \d+/)).toBeVisible();
  await snap(page, "mysql-activity-summary");

  await openTreeItem(page, "Users");
  await row(page, "root").click();
  await main(page).getByRole("tab", { name: "Grants" }).click();
  await expect(row(page, "GRANT")).toBeVisible();
  await snap(page, "mysql-user-grants");
});

test("mysql activity: a read-only connection offers no kills", async ({
  page,
  connectLive,
}) => {
  const sleeper = mysqlSleep("live-mysql-read-only");
  running.push(sleeper);
  await connectLive("mysql");
  await openActivity(page, "Processlist");
  await row(page, "live-mysql-read-only").getByRole("checkbox").check();
  await expect(main(page).getByText("1 selected")).toBeVisible();
  await expect(
    main(page).getByRole("button", { name: "Kill query" }),
  ).toHaveCount(0);
  await expect(
    main(page).getByRole("button", { name: "Kill connection" }),
  ).toHaveCount(0);
  expect(sleeper.proc.exitCode).toBeNull();
});
