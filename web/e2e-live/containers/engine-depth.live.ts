import { docker, targetContainer } from "../docker";
import { expect, expectRow, grid, main, openTreeItem, test } from "../smoke";
import { snap, snapCurrent } from "../snap";
import { typeInTerminal, waitConnected } from "../terminal-helpers";

const engine = targetContainer("docker");

function row(page: import("@playwright/test").Page, text: string) {
  return grid(page).getByRole("row").filter({ hasText: text }).first();
}

test("docker depth: overview engine and disk usage, health and ports, volume users", async ({
  page,
  connectLive,
}) => {
  docker(
    "exec",
    engine,
    "sh",
    "-c",
    "docker rm -f live-health >/dev/null 2>&1; docker run -d --name live-health -p 18080:80 --health-cmd 'true' --health-interval 1s alpine:3.20 sleep 2147483647",
  );
  await page.setViewportSize({ width: 1440, height: 1000 });
  await connectLive("docker");
  await openTreeItem(page, "Overview");

  const overview = main(page);
  await expect(overview.getByText("Local volumes").first()).toBeVisible({
    timeout: 30_000,
  });
  await expect(overview.getByText("Build cache").first()).toBeVisible();
  await expect(overview.getByText(/API version/i).first()).toBeVisible();
  await snap(page, "overview");

  await openTreeItem(page, "Containers");
  await expectRow(page, "live-health");
  await expect(row(page, "live-health")).toContainText("healthy", {
    timeout: 30_000,
  });
  await expect(row(page, "live-health")).toContainText("18080->80/tcp");
  await expect(row(page, "live-stopped")).toContainText(/exited/i);
  await snap(page, "containers");

  await openTreeItem(page, "Volumes");
  await expect(row(page, "live-vol")).toContainText("live-idle", {
    timeout: 20_000,
  });
  await snap(page, "volumes");
});

test("docker depth: bulk stop and start over selected containers", async ({
  page,
  connectLive,
}) => {
  docker(
    "exec",
    engine,
    "sh",
    "-c",
    "for n in 1 2; do docker rm -f live-bulk-$n >/dev/null 2>&1; docker run -d --name live-bulk-$n alpine:3.20 sleep 2147483647 >/dev/null; done",
  );
  await connectLive("docker");
  await openTreeItem(page, "Containers");
  await expectRow(page, "live-bulk-2");
  for (const name of ["live-bulk-1", "live-bulk-2"]) {
    await row(page, name).getByRole("checkbox").check();
  }
  await main(page)
    .getByRole("button", { name: "Lifecycle", exact: true })
    .click();
  await page.getByRole("menuitem", { name: /^Stop/ }).click();
  const confirm = page.getByRole("dialog");
  if (await confirm.isVisible().catch(() => false)) {
    await confirm.getByRole("button", { name: /^Stop/ }).last().click();
  }
  await expect
    .poll(
      () =>
        docker(
          "exec",
          engine,
          "docker",
          "ps",
          "--filter",
          "name=live-bulk",
          "-q",
        ),
      { timeout: 30_000 },
    )
    .toBe("");
  await expect(row(page, "live-bulk-1")).toContainText(/exited/i, {
    timeout: 20_000,
  });
  await snap(page, "after-bulk-stop");
  docker(
    "exec",
    engine,
    "sh",
    "-c",
    "docker rm -f live-bulk-1 live-bulk-2 >/dev/null",
  );
});

test("docker depth: prune preview lists exactly what goes, then prunes", async ({
  page,
  connectLive,
}) => {
  docker(
    "exec",
    engine,
    "sh",
    "-c",
    "docker volume rm live-orphan live-late >/dev/null 2>&1; docker volume create live-orphan >/dev/null",
  );
  await connectLive("docker");
  await openTreeItem(page, "Volumes");
  await expectRow(page, "live-orphan");
  await main(page).getByRole("button", { name: "Prune unused" }).click();
  const dialog = page.getByRole("dialog");
  await expect(dialog.getByText("live-orphan")).toBeVisible({
    timeout: 20_000,
  });
  await expect(dialog.getByText("live-vol", { exact: true })).toHaveCount(0);
  await expect(
    dialog.getByText(/^\d+ volumes?, .+ will be freed$/),
  ).toBeVisible();
  await expect(dialog.getByRole("button", { name: "Cancel" })).toBeVisible();
  await snapCurrent(page, "volume-prune-preview");
  // Created while the user reviews the list: the confirm never covers it.
  docker("exec", engine, "docker", "volume", "create", "live-late");
  const deleteListed = dialog.getByRole("button", {
    name: /^Delete \d+ volumes?$/,
  });
  await deleteListed.click();
  // The gateway holds the prune and names the phrase: the number listed.
  const phrase = dialog.getByRole("textbox");
  await expect(phrase).toBeFocused();
  const count = (await dialog.locator("label strong").textContent())?.trim();
  await expect(deleteListed).toBeDisabled();
  await phrase.fill(count ?? "");
  await snapCurrent(page, "volume-prune-typed");
  await deleteListed.click();
  await expect
    .poll(() => docker("exec", engine, "docker", "volume", "ls", "-q"), {
      timeout: 30_000,
    })
    .not.toContain("live-orphan");
  const left = docker("exec", engine, "docker", "volume", "ls", "-q");
  expect(left).toContain("live-vol");
  expect(left).toContain("live-late");
  docker("exec", engine, "docker", "volume", "rm", "live-late");
});

test("docker depth: a prune over more than one confirm deletes exactly the 1000 it listed", async ({
  page,
  connectLive,
}) => {
  test.setTimeout(240_000);
  const count = () =>
    docker(
      "exec",
      engine,
      "sh",
      "-c",
      "docker volume ls -q | grep -c '^bulk-' || true",
    ).trim();
  const all = () =>
    Number(
      docker("exec", engine, "sh", "-c", "docker volume ls -q | wc -l").trim(),
    );
  docker(
    "exec",
    engine,
    "sh",
    "-c",
    "docker volume ls -q | grep '^bulk-' | xargs -r docker volume rm >/dev/null; for i in $(seq 1 1004); do echo bulk-$i; done | xargs -P 16 -n 50 sh -c 'for v; do docker volume create $v >/dev/null; done' _",
  );
  expect(count()).toBe("1004");
  const before = all();
  await connectLive("docker");
  await openTreeItem(page, "Volumes");
  await main(page).getByRole("button", { name: "Prune unused" }).click();
  const dialog = page.getByRole("dialog");
  await expect(dialog.getByText(/^\d+ volumes match\./)).toBeVisible({
    timeout: 30_000,
  });
  await dialog.getByRole("button", { name: "Delete 1000 volumes" }).click();
  await dialog.getByRole("textbox").fill("1000");
  await dialog.getByRole("button", { name: "Delete 1000 volumes" }).click();
  await expect.poll(all, { timeout: 120_000 }).toBe(before - 1000);
  docker(
    "exec",
    engine,
    "sh",
    "-c",
    "docker volume ls -q | grep '^bulk-' | xargs -r docker volume rm >/dev/null",
  );
});

test("docker depth: image pull streams progress to a done state", async ({
  page,
  connectLive,
}) => {
  docker(
    "exec",
    engine,
    "sh",
    "-c",
    "docker image rm busybox:1.36 >/dev/null 2>&1 || true",
  );
  await connectLive("docker");
  await openTreeItem(page, "Images");
  await expectRow(page, "alpine");
  await expect(row(page, "alpine")).toContainText("3.20");
  await main(page).getByRole("button", { name: "Pull image" }).click();
  const form = page.getByRole("dialog");
  await form.getByRole("combobox").first().fill("busybox:1.36");
  await snapCurrent(page, "pull-form");
  await form.getByRole("button", { name: /Pull/ }).last().click();
  await expect(page.getByText(/Pulled .*busybox:1\.36/)).toBeVisible({
    timeout: 120_000,
  });
  await expect(page.getByText("Task completed.")).toBeVisible();
  await expect(page.getByRole("button", { name: "Reconnect" })).toHaveCount(0);
  await snap(page, "pull-done");
  expect(
    docker("exec", engine, "docker", "image", "ls", "-q", "busybox:1.36"),
  ).not.toBe("");
});

test("docker depth: an image's tags read as chips", async ({
  page,
  connectLive,
}) => {
  const tags = [
    "alpine:live-chip",
    "registry.example.com/platform/team/a-rather-long-repository-name-for-wrapping:live-chip-with-a-long-tag",
  ];
  for (const tag of tags)
    docker("exec", engine, "docker", "image", "tag", "alpine:3.20", tag);
  try {
    await connectLive("docker");
    await openTreeItem(page, "Images");
    await expectRow(page, "alpine");
    await row(page, "alpine")
      .first()
      .getByRole("button", { name: "Row actions" })
      .click();
    await page.getByRole("menuitem", { name: "Open" }).click();
    const chips = main(page).locator("[data-list-chips]").first();
    await expect(chips).toBeVisible({ timeout: 20_000 });
    await expect(chips).toContainText("alpine:3.20");
    await expect(main(page).locator("[data-list-chips]").nth(1)).toContainText(
      "alpine@sha256:",
    );
    for (const tag of tags)
      await expect(chips.getByText(tag, { exact: true })).toBeVisible();
    const long = chips.getByText(tags[1], { exact: true });
    expect(
      await long.evaluate((el) => el.scrollWidth <= el.clientWidth + 1),
    ).toBe(true);
    await snap(page, "image-tags-chips");
    await page.setViewportSize({ width: 820, height: 900 });
    expect(
      await long.evaluate((el) => el.scrollWidth <= el.clientWidth + 1),
    ).toBe(true);
    await snapCurrent(page, "image-tags-chips-narrow");
  } finally {
    for (const tag of tags)
      docker("exec", engine, "docker", "image", "rm", tag);
  }
});

test("swarm depth: secrets and configs with their services, one-click node availability", async ({
  page,
  connectLive,
}) => {
  docker(
    "exec",
    engine,
    "sh",
    "-c",
    "docker config rm live-conf >/dev/null 2>&1; printf 'listen 80;' | docker config create live-conf - >/dev/null",
  );
  await connectLive("swarm");
  await openTreeItem(page, "Secrets");
  await main(page).getByRole("button", { name: "Create secret" }).click();
  const form = page.getByRole("dialog");
  const name = `live_secret_${Date.now()}`;
  await form.getByLabel("Name").fill(name);
  await form.getByLabel("Value").fill("s3cr3t-value");
  await snapCurrent(page, "secret-create");
  await form
    .getByRole("button", { name: /Create secret|Run|Submit/ })
    .last()
    .click();
  await expectRow(page, name);
  expect(
    docker("exec", engine, "docker", "secret", "ls", "--format", "{{.Name}}"),
  ).toContain(name);
  await snap(page, "secrets");
  docker("exec", engine, "docker", "secret", "rm", name);

  await openTreeItem(page, "Configs");
  await expectRow(page, "live-conf");
  await row(page, "live-conf").getByRole("gridcell").nth(1).click();
  await main(page).getByRole("tab", { name: "Data" }).click();
  await expect(main(page).getByText("listen 80;")).toBeVisible({
    timeout: 20_000,
  });
  await snap(page, "config-data");

  await openTreeItem(page, "Nodes");
  await expectRow(page, /ready/i);
  const node = grid(page).getByRole("row").nth(1);
  await node.getByRole("checkbox").check();
  await main(page)
    .getByRole("button", { name: "Availability", exact: true })
    .click();
  await page.getByRole("menuitem", { name: "Drain" }).click();
  const confirm = page.getByRole("dialog");
  const phrase = confirm.getByRole("textbox");
  if (await phrase.isVisible().catch(() => false)) {
    const want = (
      await confirm.locator("code, strong").first().textContent()
    )?.trim();
    await phrase.fill(want ?? "");
  }
  await confirm.getByRole("button", { name: "Drain" }).last().click();
  await expect
    .poll(
      () =>
        docker(
          "exec",
          engine,
          "docker",
          "node",
          "ls",
          "--format",
          "{{.Availability}}",
        ),
      { timeout: 30_000 },
    )
    .toBe("Drain");
  await snap(page, "node-drained");
  docker(
    "exec",
    engine,
    "sh",
    "-c",
    "docker node update --availability active $(docker node ls -q) >/dev/null",
  );
});

function idleTop(): string[] {
  return docker("exec", engine, "docker", "top", "live-idle", "-o", "pid,args")
    .trim()
    .split("\n")
    .slice(1);
}

async function openIdleExec(
  page: import("@playwright/test").Page,
  connectLive: (protocol: "docker") => Promise<unknown>,
) {
  await connectLive("docker");
  await openTreeItem(page, "Containers");
  await row(page, "live-idle").getByRole("gridcell").nth(1).click();
  await main(page).getByRole("tab", { name: "Exec" }).click();
  await waitConnected(page);
}

const uniqueSleep = () => `sleep ${7000 + Math.floor(Math.random() * 999)}`;

test("docker depth: closing an exec terminal leaves no shell running in the container", async ({
  page,
  connectLive,
}) => {
  const marker = uniqueSleep();
  const before = idleTop().length;
  await openIdleExec(page, connectLive);
  await typeInTerminal(page, marker);
  await expect.poll(() => idleTop().join("\n")).toContain(marker);
  await page.getByRole("button", { name: /^Close .*live-idle/ }).click();
  await expect.poll(idleTop, { timeout: 15_000 }).toHaveLength(before);
  expect(idleTop().join("\n")).not.toContain(marker);
});

test("docker depth: closing an exec terminal ends a shell that ignores hangup but keeps its nohup job", async ({
  page,
  connectLive,
}) => {
  const job = uniqueSleep();
  const before = idleTop().length;
  await openIdleExec(page, connectLive);
  await typeInTerminal(page, `nohup ${job} >/dev/null 2>&1 &`);
  await typeInTerminal(page, `trap "" HUP`);
  await expect.poll(() => idleTop().join("\n")).toContain(job);
  expect(idleTop()).toHaveLength(before + 2);
  await page.getByRole("button", { name: /^Close .*live-idle/ }).click();
  await expect.poll(idleTop, { timeout: 15_000 }).toHaveLength(before + 1);
  expect(idleTop().join("\n")).toContain(job);
  docker("exec", engine, "docker", "exec", "live-idle", "pkill", "-f", job);
});

const composeDir = (project: string) => `/srv/${project}`;

// A real `docker compose up` from a file, so every container carries the
// labels Compose writes (working dir, config files, service).
function composeUp(project: string, services: string[]) {
  const file = [
    "services:",
    ...services.flatMap((s) => [
      `  ${s}:`,
      "    image: alpine:3.20",
      "    command: sleep 2147483647",
    ]),
  ].join("\n");
  const dir = composeDir(project);
  docker(
    "exec",
    engine,
    "sh",
    "-c",
    `mkdir -p ${dir} && printf '%b\\n' '${file}' > ${dir}/compose.yaml && docker compose -p ${project} --project-directory ${dir} -f ${dir}/compose.yaml up -d --quiet-pull >/dev/null`,
  );
}

function composeDown(project: string) {
  const dir = composeDir(project);
  docker(
    "exec",
    engine,
    "sh",
    "-c",
    `docker compose -p ${project} -f ${dir}/compose.yaml down -t 1 >/dev/null 2>&1; rm -rf ${dir}`,
  );
}

function runningIn(project: string): string {
  return docker(
    "exec",
    engine,
    "docker",
    "ps",
    "-q",
    "--filter",
    `label=com.docker.compose.project=${project}`,
  );
}

test("docker depth: a compose project's header offers only the lifecycle its state allows", async ({
  page,
  connectLive,
}) => {
  const project = "live-shop";
  composeDown(project);
  composeUp(project, ["web", "worker"]);
  await page.setViewportSize({ width: 1440, height: 900 });
  await connectLive("docker");
  await openTreeItem(page, "Compose");
  await expect(row(page, project)).toContainText("Running", {
    timeout: 20_000,
  });
  await row(page, project).getByRole("gridcell").nth(1).click();

  const view = main(page);
  const button = (name: string) =>
    view.getByRole("button", { name, exact: true });
  await expect(button("Stop project").first()).toBeVisible({ timeout: 20_000 });
  await expect(button("Restart project").first()).toBeVisible();
  await expect(button("Start project")).toHaveCount(0);
  await expect(
    view.getByText(composeDir(project), { exact: true }),
  ).toBeVisible();
  await expect(
    view.getByText(`${composeDir(project)}/compose.yaml`, { exact: true }),
  ).toBeVisible();
  await snap(page, "compose-running-header");

  await button("Stop project").first().click();
  const confirm = page.getByRole("dialog");
  await confirm.getByRole("button", { name: /^Stop/ }).last().click();
  await expect.poll(() => runningIn(project), { timeout: 30_000 }).toBe("");
  await expect(button("Start project").first()).toBeVisible({
    timeout: 20_000,
  });
  await expect(button("Stop project")).toHaveCount(0);
  await expect(button("Restart project")).toHaveCount(0);
  await snap(page, "compose-stopped-header");

  await button("Start project").first().click();
  await confirm
    .getByRole("button", { name: /^Start/ })
    .last()
    .click();
  await expect
    .poll(() => runningIn(project).split("\n").filter(Boolean).length, {
      timeout: 30_000,
    })
    .toBe(2);
  await expect(button("Stop project").first()).toBeVisible({ timeout: 20_000 });

  composeDown(project);
});
