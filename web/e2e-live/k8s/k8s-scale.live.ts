import { docker, targetContainer } from "../docker";
import { uniqueName } from "../fixtures";
import { snap } from "../snap";
import { expandTree, expect, grid, main, openTreeItem, test } from "../smoke";

const BULK = 520;
const NS = uniqueName("pro-scale");

function kubectl(...args: string[]): string {
  return docker("exec", targetContainer("k3s"), "kubectl", ...args);
}

function podCount(): number {
  const out = kubectl("get", "pods", "-n", NS, "--no-headers", "-o", "name");
  return out.split("\n").filter(Boolean).length;
}

// The pods stay Pending on a node selector nothing matches, so 500+ objects
// cost the apiserver and the list path, not the node.
test.beforeAll(async () => {
  test.setTimeout(300_000);
  kubectl("create", "namespace", NS);
  kubectl(
    "-n",
    NS,
    "create",
    "deployment",
    "bulk",
    "--image=registry.k8s.io/pause:3.10",
    "--replicas=0",
  );
  kubectl(
    "-n",
    NS,
    "patch",
    "deployment",
    "bulk",
    "--type=merge",
    "-p",
    '{"spec":{"template":{"spec":{"nodeSelector":{"shellcn.test/none":"true"}}}}}',
  );
  kubectl("-n", NS, "scale", "deployment", "bulk", `--replicas=${BULK}`);
  await expect
    .poll(podCount, { timeout: 240_000, intervals: [2_000] })
    .toBeGreaterThanOrEqual(BULK);
});

test.afterAll(() => {
  kubectl("delete", "namespace", NS, "--wait=false");
});

test("500+ pods list fast with one list call and stay live", async ({
  page,
  connectLive,
}) => {
  test.setTimeout(240_000);
  const apiCalls: string[] = [];
  page.on("request", (req) => {
    const url = req.url();
    if (url.includes("/api/")) apiCalls.push(`${req.method()} ${url}`);
  });
  const podWatches: string[] = [];
  page.on("websocket", (ws) => {
    if (/resource\.watch/.test(ws.url()) && /kind=pod(&|$)/.test(ws.url()))
      podWatches.push(ws.url());
  });
  await connectLive("kubernetes");
  await expandTree(page, ["Workloads"]);

  const started = Date.now();
  await openTreeItem(page, "Pods");
  await expect(grid(page).getByRole("row").nth(1)).toBeVisible({
    timeout: 30_000,
  });
  const firstRowMs = Date.now() - started;
  const listCalls = apiCalls.filter((c) => /kind=pod(&|$)/.test(c));
  test
    .info()
    .annotations.push(
      { type: "first-row-ms", description: String(firstRowMs) },
      { type: "pod-list-calls", description: String(listCalls.length) },
    );
  console.log(
    `pods: first row ${firstRowMs} ms, ${listCalls.length} list call(s)`,
  );
  expect(firstRowMs).toBeLessThan(10_000);
  expect(listCalls.length).toBeLessThanOrEqual(2);

  // A watch that replayed all 520 pods would overrun its buffer, be cut off
  // and reconnect every few seconds, relisting each time. The one relist
  // allowed is the table re-anchoring once its watch reports synced.
  await page.waitForTimeout(10_000);
  const relists = apiCalls.filter((c) => /kind=pod(&|$)/.test(c)).length;
  console.log(
    `pods: ${podWatches.length} watch socket(s), ${relists} list call(s) after 10 s`,
  );
  expect(podWatches.length).toBe(1);
  expect(relists).toBeLessThanOrEqual(2);

  await main(page).getByPlaceholder("Filter…").fill("bulk");
  await expect(grid(page).getByRole("row").nth(1)).toContainText("bulk");
  await snap(page, "pods-520");

  const before = Date.now();
  kubectl("-n", NS, "scale", "deployment", "bulk", "--replicas=0");
  await expect(
    grid(page).getByRole("row").filter({ hasText: "bulk" }),
  ).toHaveCount(0, { timeout: 120_000 });
  console.log(`pods: scale-down to 0 visible after ${Date.now() - before} ms`);
});
