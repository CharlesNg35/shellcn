import { docker, targetContainer } from "../docker";
import {
  confirmTypedName,
  expect,
  grid,
  main,
  openTreeItem,
  test,
} from "../smoke";
import { openConnection } from "../fixtures";
import { connectionId } from "../k8s/proxy";
import { snap, snapOverlay } from "../snap";
import type { Page } from "@playwright/test";

const engine = targetContainer("docker");
const project = "live-edit";
const root = "/srv/stacks";
const dir = `${root}/${project}`;
const file = `${dir}/compose.yaml`;
const roots = `${root}\n/srv/linkroot`;
const secret = "SECRET-HASH";

const service = (name: string) =>
  `  ${name}:\n    image: alpine:3.20\n    command: sleep 2147483647\n`;
const planted = [
  "zzetc",
  "zzetcyml",
  "zzssh",
  "zzdocker",
  "zzoutside",
  "zzlink",
  "zzsibling",
  "zzfilelink",
  "zzrootlink",
  "zzrace",
];

function onHost(script: string): string {
  return docker("exec", engine, "sh", "-c", script);
}

function running(): string[] {
  return onHost(
    `docker ps --filter label=com.docker.compose.project=${project} --format '{{.Label "com.docker.compose.service"}}'`,
  )
    .split("\n")
    .filter(Boolean)
    .sort();
}

function down(): void {
  onHost(
    `[ -f /tmp/zzrace.pid ] && kill $(cat /tmp/zzrace.pid); rm -f /tmp/zzrace.pid; [ -f ${file} ] && docker compose -p ${project} -f ${file} down -t 1 >/dev/null 2>&1; rm -rf ${root} /srv/other /srv/secretdir /srv/linkroot /etc/zz-secret /etc/zz-secret.yml /root/.ssh/zz.yml; for c in ${planted.join(" ")}; do docker rm -f $c >/dev/null 2>&1; done; true`,
  );
}

// plant starts a container whose Compose labels claim a project at wd with
// files, as any image's LABELs can.
function plant(name: string, wd: string, files: string): void {
  onHost(
    `docker run -d --name ${name} --label com.docker.compose.project=${name} --label com.docker.compose.project.working_dir=${wd} --label com.docker.compose.project.config_files=${files} --label com.docker.compose.service=s alpine:3.20 sleep 2147483647 >/dev/null`,
  );
}

// pinRoots sets the Compose project roots on the connection's edit form,
// pins them through the agent and reconnects. The agent must be online, so
// roots are set once the connection exists.
async function pinRoots(page: Page, name: string, shot?: string) {
  const view = main(page);
  await view.getByRole("button", { name: "Disconnect" }).click();
  await view
    .getByRole("button", { name: "Edit connection", exact: true })
    .click();
  const form = page.getByRole("dialog", { name: "Edit connection" });
  await form
    .getByRole("textbox", { name: "Compose project roots" })
    .fill(roots);
  await expect(
    form.getByRole("textbox", { name: "Root pins" }),
    "only Pin roots fills the pins",
  ).toHaveAttribute("readonly", "");
  // Saving unpinned roots goes straight to the pin review: it is the next
  // step, not an error.
  await form.getByRole("button", { name: "Save changes" }).click();
  const review = page.getByRole("dialog", { name: "Review root pins" });
  await expect(review).toContainText("/srv/linkroot", { timeout: 60_000 });
  await expect(page.getByText("Could not save connection")).toHaveCount(0);
  if (shot) await snapOverlay(page, shot);
  await review.getByRole("button", { name: "Use these pins" }).click();
  await expect(form.getByRole("textbox", { name: "Root pins" })).toHaveValue(
    new RegExp(`^${root} \\d+:\\d+ /`),
  );
  await form.getByRole("button", { name: "Save changes" }).click();
  await expect(page.getByText("Connection updated").first()).toBeVisible();
  await openConnection(page, name);
  await expect(view.getByRole("button", { name: "Disconnect" })).toBeVisible({
    timeout: 30_000,
  });
}

async function send(page: Page, url: string, data: unknown) {
  const me = (await (await page.request.get("/api/auth/me")).json()) as {
    csrfToken?: string;
  };
  return page.request.post(url, {
    headers: { "X-CSRF-Token": me.csrfToken ?? "" },
    data,
  });
}

async function openProject(page: Page): Promise<void> {
  await openTreeItem(page, "Compose");
  await grid(page)
    .getByRole("row")
    .filter({ hasText: project })
    .first()
    .getByRole("gridcell")
    .nth(1)
    .click();
  await main(page).getByRole("tab", { name: "Compose file" }).click();
}

async function openEditor(page: Page): Promise<string> {
  let fileURL = "";
  page.on("request", (r) => {
    if (/compose\.file/.test(r.url()) && r.method() === "GET")
      fileURL = r.url();
  });
  await openProject(page);
  await expect(
    main(page).getByRole("textbox", { name: "Code editor" }),
  ).toContainText("image: alpine:3.20", { timeout: 30_000 });
  return fileURL;
}

// fileOf reads the editor's file of another project through the same route
// the editor used.
async function fileOf(
  page: Page,
  fileURL: string,
  name: string,
): Promise<{ status: number; body: string }> {
  const u = new URL(fileURL);
  for (const k of [...u.searchParams.keys()])
    if (/project/.test(k)) u.searchParams.set(k, name);
  const res = await page.request.get(u.toString());
  return { status: res.status(), body: await res.text() };
}

function startProject(): void {
  onHost(
    `mkdir -p ${dir} && printf '%s' 'services:\n${service("web")}' > ${file} && docker compose -p ${project} -f ${file} up -d --quiet-pull >/dev/null`,
  );
}

test.afterEach(down);

test("docker compose editor: an invalid edit is refused, a valid one is reviewed, confirmed and deployed", async ({
  page,
  connectLive,
  issues,
}) => {
  test.setTimeout(180_000);
  // The refused edit is a 400 from the check, and the unpinned save a 400 from
  // the form, which the browser logs.
  issues.allow(/status of 400 \(Bad Request\)/);
  down();
  startProject();
  onHost("mkdir -p /srv/linkroot");
  await page.setViewportSize({ width: 1440, height: 900 });
  const conn = await connectLive("docker");
  await pinRoots(page, conn.name, "pin-roots-review");
  await openEditor(page);
  const view = main(page);
  const editor = view.getByRole("textbox", { name: "Code editor" });
  const deploy = view.getByRole("button", { name: "Deploy", exact: true });
  await expect(deploy).toBeDisabled();

  await editor.click();
  await page.keyboard.press("ControlOrMeta+a");
  await page.keyboard.insertText("services:\n  web:\n    imag: alpine\n");
  await deploy.click();
  const refused = view.getByRole("alert");
  await expect(refused).toContainText(file, { timeout: 60_000 });
  await expect(refused).toContainText("imag");
  await expect(page.getByRole("dialog")).toHaveCount(0);
  await snap(page, "invalid-edit-refused");
  expect(onHost(`cat ${file}`)).not.toContain("imag:");

  await editor.click();
  await page.keyboard.press("ControlOrMeta+a");
  await page.keyboard.insertText(
    `services:\n${service("web")}${service("extra")}    environment:\n      MODE: \${SHELLCN_LIVE_UNSET}\n`,
  );
  await deploy.click();
  const review = page.getByRole("dialog", { name: "Review changes" });
  await expect(review).toBeVisible({ timeout: 60_000 });
  await expect(review).toContainText("extra:");
  await expect(review).toContainText(
    'The "SHELLCN_LIVE_UNSET" variable is not set',
  );
  await expect(review).toContainText(".env file only");
  await snapOverlay(page, "review-before-deploy");
  await review.getByRole("button", { name: "Deploy", exact: true }).click();
  // The deploy route is critical: the core's held-confirmation asks for the
  // typed name where it is enforced.
  const held = page
    .getByRole("dialog")
    .filter({ has: page.locator("label strong") });
  if (
    await held
      .first()
      .waitFor({ timeout: 5_000 })
      .then(() => true)
      .catch(() => false)
  ) {
    await confirmTypedName(page);
  }

  await expect(page.getByText("Deployed").first()).toBeVisible({
    timeout: 120_000,
  });
  await expect.poll(running, { timeout: 60_000 }).toEqual(["extra", "web"]);
  expect(onHost(`cat ${file}`)).toContain("extra:");
  await expect(deploy).toBeDisabled();
  await snap(page, "deployed");
});

test("docker compose editor: off until an administrator sets the project roots", async ({
  page,
  connectLive,
  issues,
}) => {
  test.setTimeout(120_000);
  issues.allow(/status of [45]\d\d/);
  down();
  startProject();
  await page.setViewportSize({ width: 1440, height: 900 });
  await connectLive("docker");
  await openProject(page);
  const view = main(page);
  await expect(view.getByText("Compose project roots").first()).toBeVisible({
    timeout: 30_000,
  });
  await expect(view).toContainText("An administrator turns it on");
  await expect(view).toContainText("Pin roots");
  await expect(view).not.toContainText("image: alpine:3.20");
  await expect(view.getByRole("button", { name: "Retry" })).toHaveCount(0);
  await expect(view.locator('[data-test="editor-save"]')).toHaveCount(0);
  // The editor says it inline; no app-wide error toast repeats it, and no
  // owner-only poll adds one.
  await page.waitForTimeout(3_000);
  await expect(page.locator('.shell-toast[role="alert"]')).toHaveCount(0);
  await snap(page, "roots-not-set");
  await view.getByRole("button", { name: "Open admin settings" }).click();
  const form = page.getByRole("dialog", { name: "Edit connection" });
  await expect(
    form.getByRole("textbox", { name: "Compose project roots" }),
  ).toBeVisible({ timeout: 15_000 });
  await snapOverlay(page, "roots-not-set-opens-settings");
});

test("docker compose editor: projects outside the roots, links out of a root, a symlinked root and a swap race are refused", async ({
  page,
  connectLive,
  issues,
}) => {
  test.setTimeout(300_000);
  issues.allow(/status of [45]\d\d/);
  down();
  startProject();
  onHost("mkdir -p /srv/linkroot");
  await page.setViewportSize({ width: 1440, height: 900 });
  const conn = await connectLive("docker");
  await pinRoots(page, conn.name);
  // Once pinned, the second root is swapped for a link to /etc.
  const s = `root:${secret}:1::::::`;
  onHost(
    [
      `echo '${s}' > /etc/zz-secret`,
      "cp /etc/zz-secret /etc/zz-secret.yml",
      "mkdir -p /root/.ssh /srv/other/app /srv/secretdir",
      "cp /etc/zz-secret /root/.ssh/zz.yml",
      "cp /etc/zz-secret /srv/other/app/compose.yml",
      "cp /etc/zz-secret /srv/secretdir/compose.yml",
      `ln -sfn /etc ${root}/zzlink`,
      `mkdir -p ${root}/zzother && cp /etc/zz-secret ${root}/zzother/compose.yml && ln -sfn ${root}/zzother ${root}/zzsib`,
      `mkdir -p ${root}/zzfl && ln -sfn /etc/zz-secret.yml ${root}/zzfl/compose.yml`,
      "rmdir /srv/linkroot && ln -sfn /etc /srv/linkroot",
      `mkdir -p ${root}/zzrace/real && printf 'services: {}\\n' > ${root}/zzrace/real/compose.yml`,
    ].join(" && "),
  );
  plant("zzetc", "/etc", "/etc/zz-secret");
  plant("zzetcyml", "/etc", "/etc/zz-secret.yml");
  plant("zzssh", "/root/.ssh", "/root/.ssh/zz.yml");
  plant("zzdocker", "/var/lib/docker", "/var/lib/docker/zz.yml");
  plant("zzoutside", "/srv/other/app", "/srv/other/app/compose.yml");
  plant("zzlink", `${root}/zzlink`, `${root}/zzlink/zz-secret.yml`);
  plant("zzsibling", `${root}/zzsib`, `${root}/zzsib/compose.yml`);
  plant("zzfilelink", `${root}/zzfl`, `${root}/zzfl/compose.yml`);
  plant("zzrootlink", "/srv/linkroot", "/srv/linkroot/zz-secret.yml");
  plant("zzrace", `${root}/zzrace`, `${root}/zzrace/sub/compose.yml`);

  const fileURL = await openEditor(page);
  expect(fileURL).not.toBe("");
  const refusals: string[] = [];
  for (const name of planted.filter((n) => n !== "zzrace")) {
    const { status, body } = await fileOf(page, fileURL, name);
    expect(status, `${name}: ${body}`).toBeGreaterThanOrEqual(400);
    expect(body, name).not.toContain(secret);
    refusals.push(`${name}: ${status} ${body}`);
  }
  console.log(refusals.join("\n"));

  // Pinning again now that the root is a link is refused, so the link's
  // target cannot become the pin.
  const repin = await send(page, "/api/plugins/docker/config/probe", {
    field: "compose_root_pins",
    transport: "agent",
    connectionId: await connectionId(page, conn.name),
    config: { compose_roots: roots },
  });
  const repinBody = await repin.text();
  expect(repin.status(), repinBody).toBe(400);
  expect(repinBody).toContain("is a link to another folder");

  // Swap the project's subfolder between a real folder and a link out of the
  // root while reading through it.
  onHost(
    `cd ${root}/zzrace && (while :; do ln -sfn real sub; ln -sfn /srv/secretdir sub; done) >/dev/null 2>&1 & echo $! > /tmp/zzrace.pid`,
  );
  let served = 0;
  const reads = 40;
  for (let i = 0; i < reads; i++) {
    const { status, body } = await fileOf(page, fileURL, "zzrace");
    expect(body, `race read ${i}`).not.toContain(secret);
    if (status === 200) served++;
  }
  console.log(
    `swap race: ${served} of ${reads} reads served the real file, 0 leaked`,
  );

  const view = main(page);
  const editor = view.getByRole("textbox", { name: "Code editor" });
  await editor.click();
  await page.keyboard.press("ControlOrMeta+a");
  await page.keyboard.insertText(
    `include:\n  - git@127.0.0.1:x/y.git\nservices:\n${service("web")}`,
  );
  await view.getByRole("button", { name: "Deploy", exact: true }).click();
  const refused = view.getByRole("alert");
  await expect(refused).toContainText("remote", { timeout: 30_000 });
  await expect(page.getByRole("dialog")).toHaveCount(0);
  await snap(page, "remote-include-refused");
  expect(onHost(`cat ${file}`)).not.toContain("include:");
  expect(
    onHost("cat /etc/zz-secret.yml /srv/secretdir/compose.yml"),
  ).not.toContain("include:");
});
