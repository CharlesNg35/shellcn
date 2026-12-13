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

const engine = targetContainer("docker");
const project = "live-edit";
const dir = `/srv/${project}`;
const file = `${dir}/compose.yaml`;

const service = (name: string) =>
  `  ${name}:\n    image: alpine:3.20\n    command: sleep 2147483647\n`;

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
    `[ -f ${file} ] && docker compose -p ${project} -f ${file} down -t 1 >/dev/null 2>&1; rm -rf ${dir}; true`,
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
  onHost(
    `mkdir -p ${dir} && printf '%s' 'services:\n${service("web")}' > ${file} && docker compose -p ${project} -f ${file} up -d --quiet-pull >/dev/null`,
  );
  await page.setViewportSize({ width: 1440, height: 900 });
  await connectLive("docker");
  await openTreeItem(page, "Compose");
  await grid(page)
    .getByRole("row")
    .filter({ hasText: project })
    .first()
    .getByRole("gridcell")
    .nth(1)
    .click();

  const view = main(page);
  await view.getByRole("tab", { name: "Compose file" }).click();
  const editor = view.getByRole("textbox", { name: "Code editor" });
  await expect(editor).toContainText("image: alpine:3.20", {
    timeout: 30_000,
  });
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
    `services:\n${service("web")}${service("extra")}`,
  );
  await deploy.click();
  const review = page.getByRole("dialog", { name: "Review changes" });
  await expect(review).toBeVisible({ timeout: 60_000 });
  await expect(review).toContainText("extra:");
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
