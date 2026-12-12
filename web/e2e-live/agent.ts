import { statSync } from "node:fs";
import { resolve } from "node:path";
import { expect, type Page } from "@playwright/test";
import { docker, slotLabel } from "./docker";
import { live } from "./env";
import { liveShot } from "./screens";

// Where an enrolled agent runs: next to a seeded engine socket, or as a plain
// host monitor inside its own container.
export type AgentHost = "docker" | "podman" | "host";

const socketMounts: Record<AgentHost, string[]> = {
  docker: ["-v", `${live.composeProject}_docker-run:/var/run`],
  podman: ["-v", `${live.composeProject}_podman-run:/run/podman`],
  host: [],
};

const TOKEN = /SHELLCN_ENROLL_TOKEN["']?\s*[=:]\s*["']?([A-Za-z0-9_-]{16,})/;

async function installCommandToken(page: Page): Promise<string> {
  const main = page.getByRole("main");
  await main.getByRole("button", { name: "Set up agent" }).click();
  await expect(
    main.getByRole("heading", { name: "Connect the agent" }),
  ).toBeVisible();
  await expect(main.getByText(/disconnected/i)).toHaveCount(0);
  await liveShot(page, "agent-setup");
  await main.getByRole("button", { name: "Generate install command" }).click();
  const command = main.locator("pre").first();
  await expect(command).toContainText("SHELLCN_ENROLL_TOKEN");
  const match = TOKEN.exec(await command.innerText());
  if (!match) throw new Error("no enrollment token in the install command");
  return match[1];
}

// A missing bind source makes `-v` create a root-owned directory in its place,
// so require a built binary and mount it with --mount, which never creates it.
function agentBinary(): string {
  const binary = resolve(live.root, "bin/shellcn-agent");
  if (!statSync(binary, { throwIfNoEntry: false })?.isFile()) {
    throw new Error(
      `agent binary missing at ${binary}; run \`make build-agent\` first`,
    );
  }
  return binary;
}

function runAgent(
  host: AgentHost,
  token: string,
  tag: string,
  binary: string,
): string {
  const name = `${live.composeProject}-agent-${tag}-${Date.now().toString(36)}`;
  docker(
    "run",
    "-d",
    "--name",
    name,
    "--label",
    slotLabel,
    "--network",
    "host",
    ...socketMounts[host],
    "--mount",
    `type=bind,src=${binary},dst=/shellcn-agent,readonly`,
    "-e",
    `SHELLCN_CONNECT_URL=ws://127.0.0.1:${live.serverPort}/api/agent/connect`,
    "-e",
    "SHELLCN_INSECURE=1",
    "-e",
    `SHELLCN_ENROLL_TOKEN=${token}`,
    "alpine:3.20",
    "/shellcn-agent",
  );
  return name;
}

// Enrolls through the real install-command UI, then runs the agent with the
// issued token. The selected connection must be an agent-transport one.
// `started` receives the container before the online wait so callers can
// always remove it.
export async function enrollAgent(
  page: Page,
  host: AgentHost,
  tag: string,
  started: (container: string) => void,
): Promise<void> {
  const binary = agentBinary();
  const token = await installCommandToken(page);
  started(runAgent(host, token, tag, binary));
  const main = page.getByRole("main");
  await expect(main.getByText(/Agent (online|connected)/).first()).toBeVisible({
    timeout: 30_000,
  });
  await expect(
    main.getByRole("button", { name: "Connect", exact: true }),
  ).toBeEnabled();
}

export function removeAgent(container: string): void {
  docker("rm", "-f", container);
}
