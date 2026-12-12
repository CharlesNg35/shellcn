import { docker, liveNetwork, targetContainer } from "./docker";

// Target-side faults. `service` is the compose service name (e.g. "postgres");
// pass a full container name with `{ container }` for agents.
type Target = string | { container: string };

function name(target: Target): string {
  return typeof target === "string"
    ? targetContainer(target)
    : target.container;
}

export function disconnectNetwork(target: Target): void {
  docker("network", "disconnect", "--force", liveNetwork, name(target));
}

export function reconnectNetwork(target: Target): void {
  const service = typeof target === "string" ? [`--alias`, target] : [];
  docker("network", "connect", ...service, liveNetwork, name(target));
}

export function killTarget(target: Target, signal = "KILL"): void {
  docker("kill", "--signal", signal, name(target));
}

export function startTarget(target: Target): void {
  docker("start", name(target));
}

export function restartTarget(target: Target): void {
  docker("restart", "--time", "2", name(target));
}

export function pauseTarget(target: Target): void {
  docker("pause", name(target));
}

export function unpauseTarget(target: Target): void {
  docker("unpause", name(target));
}

export async function waitHealthy(
  target: Target,
  timeoutMs = 120_000,
): Promise<void> {
  const deadline = Date.now() + timeoutMs;
  for (;;) {
    const status = docker(
      "inspect",
      "--format",
      "{{if .State.Health}}{{.State.Health.Status}}{{else}}{{.State.Status}}{{end}}",
      name(target),
    );
    if (status === "healthy" || status === "running") return;
    if (Date.now() > deadline) {
      throw new Error(
        `${name(target)} not healthy after ${timeoutMs}ms: ${status}`,
      );
    }
    await new Promise((r) => setTimeout(r, 500));
  }
}
