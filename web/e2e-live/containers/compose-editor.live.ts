import { docker, targetContainer } from "../docker";
import {
  confirmTypedName,
  expect,
  grid,
  main,
  openTreeItem,
  test,
} from "../smoke";
import { snap, snapOverlay } from "../snap";
import type { Page } from "@playwright/test";

const engine = targetContainer("docker");
const project = "live-edit";
const dir = `/srv/${project}`;
const file = `${dir}/compose.yaml`;

const service = (name: string) =>
  `  ${name}:\n    image: alpine:3.20\n    command: sleep 2147483647\n`;
const planted = ["zzetc", "zzetcyml", "zzssh", "zzdocker", "zzlink"];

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
    `[ -f ${file} ] && docker compose -p ${project} -f ${file} down -t 1 >/dev/null 2>&1; rm -rf ${dir} /srv/zzlink /etc/zz-secret /etc/zz-secret.yml /root/.ssh/zz.yml; for c in ${planted.join(" ")}; do docker rm -f $c >/dev/null 2>&1; done; true`,
  );
}

// plant starts a container whose Compose labels claim a project at wd with
// files, as any image's LABELs can.
function plant(name: string, wd: string, files: string): void {
  onHost(
    `docker run -d --name ${name} --label com.docker.compose.project=${name} --label com.docker.compose.project.working_dir=${wd} --label com.docker.compose.project.config_files=${files} --label com.docker.compose.service=s alpine:3.20 sleep 2147483647 >/dev/null`,
  );
}

async function openEditor(page: Page): Promise<string> {
  let fileURL = "";
  page.on("request", (r) => {
    if (/compose\.file/.test(r.url()) && r.method() === "GET")
      fileURL = r.url();
  });
  await openTreeItem(page, "Compose");
  await grid(page)
    .getByRole("row")
    .filter({ hasText: project })
    .first()
    .getByRole("gridcell")
    .nth(1)
    .click();
  await main(page).getByRole("tab", { name: "Compose file" }).click();
  await expect(
    main(page).getByRole("textbox", { name: "Code editor" }),
  ).toContainText("image: alpine:3.20", { timeout: 30_000 });
  return fileURL;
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
  // The refused edit is a 400 from the check, which the browser logs.
  issues.allow(/status of 400 \(Bad Request\)/);
  down();
  startProject();
  await page.setViewportSize({ width: 1440, height: 900 });
  await connectLive("docker");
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

test("docker compose editor: labels that point at system directories or remote includes are refused", async ({
  page,
  connectLive,
  issues,
}) => {
  test.setTimeout(180_000);
  issues.allow(/status of 400 \(Bad Request\)/);
  down();
  startProject();
  onHost(
    "echo 'root:SECRET-HASH:1::::::' > /etc/zz-secret && cp /etc/zz-secret /etc/zz-secret.yml && mkdir -p /root/.ssh /srv && cp /etc/zz-secret /root/.ssh/zz.yml && ln -sfn /etc /srv/zzlink",
  );
  plant("zzetc", "/etc", "/etc/zz-secret");
  plant("zzetcyml", "/etc", "/etc/zz-secret.yml");
  plant("zzssh", "/root/.ssh", "/root/.ssh/zz.yml");
  plant("zzdocker", "/var/lib/docker", "/var/lib/docker/zz.yml");
  plant("zzlink", "/srv/zzlink", "/srv/zzlink/zz-secret.yml");

  await page.setViewportSize({ width: 1440, height: 900 });
  await connectLive("docker");
  const fileURL = await openEditor(page);
  expect(fileURL).not.toBe("");
  for (const name of planted) {
    const u = new URL(fileURL);
    for (const k of [...u.searchParams.keys()])
      if (/project/.test(k)) u.searchParams.set(k, name);
    const res = await page.request.get(u.toString());
    const body = await res.text();
    expect(res.status(), `${name}: ${body}`).toBeGreaterThanOrEqual(400);
    expect(body, name).not.toContain("SECRET-HASH");
  }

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
});
