import { docker, targetContainer } from "../docker";

export const IMAGE = "docker.io/library/alpine:3.20";

// Mixed levels, ANSI colors, JSON and non-ASCII text, `rate` lines a second.
const SPAM = String.raw`BEGIN {
  n = 0
  split("INFO WARN ERROR DEBUG", lv, " ")
  while (1) {
    for (i = 0; i < rate / 10; i++) {
      n++
      l = lv[(n % 4) + 1]
      if (n % 4 == 2) printf "\033[31m%s\033[0m request %d failed ünïcødé ✓ path=/api/v1/items/%d\n", l, n, n
      else if (n % 7 == 0) printf "{\"level\":\"warn\",\"msg\":\"slow query\",\"n\":%d}\n", n
      else printf "%s request %d done in %dms \033[32mok\033[0m\n", l, n, n % 97
    }
    fflush()
    system("usleep 100000")
  }
}`;

export type Engine = "docker" | "podman";

function stderrOf(err: unknown): string {
  const out = (err as { stderr?: unknown }).stderr;
  return typeof out === "string" ? out : String(err);
}

// Starts a container in the slot's engine, or restarts it when it exists but
// stopped, so parallel workers and reruns share one set of running targets.
export function ensure(engine: Engine, name: string, args: string[]): void {
  const target = targetContainer(engine);
  let state: string | undefined;
  try {
    state = docker(
      "exec",
      target,
      engine,
      "inspect",
      "--format",
      "{{if or .State.Running .State.Restarting}}up{{else}}down{{end}}",
      name,
    );
  } catch {
    // Not created yet.
  }
  if (state === "up") return;
  if (state !== undefined) {
    docker("exec", target, engine, "start", name);
    return;
  }
  try {
    docker("exec", target, engine, "run", "-d", "--name", name, ...args);
  } catch (err) {
    if (!/already in use|already exists/i.test(stderrOf(err))) throw err;
  }
}

// The log, metrics and scenario specs read these containers: a high-rate
// mixed-level logger in both engines, a TTY logger, a crash-looping container
// and a few quiet ones for many-tab scenarios.
export function seedLogTargets(rate = 10_000): void {
  for (const engine of ["docker", "podman"] as const) {
    ensure(engine, "live-spam", [IMAGE, "awk", "-v", `rate=${rate}`, SPAM]);
  }
  ensure("docker", "live-tty", [
    "-t",
    IMAGE,
    "sh",
    "-c",
    'while :; do echo "tty $(date +%s) ✓ ünï"; usleep 20000; done',
  ]);
  ensure("docker", "live-flappy", [
    "--restart=always",
    IMAGE,
    "sh",
    "-c",
    "seq 1 2000; sleep 8; exit 1",
  ]);
  for (const i of [1, 2, 3]) {
    ensure("docker", `live-extra-${i}`, [
      IMAGE,
      "sh",
      "-c",
      `while :; do echo extra-${i} $(date +%s); sleep 0.2; done`,
    ]);
  }
}

// A labelled two-service Compose project, so merged project logs have sources.
export function seedComposeProject(): void {
  for (const svc of ["web", "worker"]) {
    ensure("docker", `live-shop-${svc}-1`, [
      "--label",
      "com.docker.compose.project=live-shop",
      "--label",
      `com.docker.compose.service=${svc}`,
      IMAGE,
      "sh",
      "-c",
      `i=0; while :; do i=$((i+1)); echo "INFO ${svc} handled job $i"; usleep 300000; done`,
    ]);
  }
}
