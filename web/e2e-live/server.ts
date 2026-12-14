import { readFileSync, readdirSync } from "node:fs";
import { resolve } from "node:path";
import { live } from "./env";

export interface ServerProbe {
  pid: number;
  rssBytes: number;
  peakRssBytes: number;
  threads: number;
  openFds: number;
  metrics: Record<string, number>;
}

function serverPid(): number {
  return Number(readFileSync(resolve(live.stateDir, "server.pid"), "utf8"));
}

function procStatus(pid: number): Record<string, string> {
  return Object.fromEntries(
    readFileSync(`/proc/${pid}/status`, "utf8")
      .split("\n")
      .filter((line) => line.includes(":"))
      .map((line) => {
        const at = line.indexOf(":");
        return [line.slice(0, at), line.slice(at + 1).trim()];
      }),
  );
}

function kib(field: string | undefined): number {
  return Number(field?.replace(/\s*kB$/, "") ?? 0);
}

function openFds(pid: number): number {
  try {
    return readdirSync(`/proc/${pid}/fd`).length;
  } catch {
    return -1;
  }
}

export function parseMetrics(text: string): Record<string, number> {
  const out: Record<string, number> = {};
  for (const line of text.split("\n")) {
    if (!line || line.startsWith("#")) continue;
    const at = line.lastIndexOf(" ");
    const value = Number(line.slice(at + 1));
    if (Number.isFinite(value)) out[line.slice(0, at)] = value;
  }
  return out;
}

// Process health comes from /proc (RSS, OS threads, fds) plus /metrics (app
// gauges and Go runtime collectors such as go_goroutines).
export async function probeServer(): Promise<ServerProbe> {
  const pid = serverPid();
  const status = procStatus(pid);
  const metrics = await serverMetrics();
  return {
    pid,
    rssBytes: kib(status.VmRSS) * 1024,
    peakRssBytes: kib(status.VmHWM) * 1024,
    threads: Number(status.Threads ?? 0),
    openFds: openFds(pid),
    metrics,
  };
}

// The metrics listener is loopback-only; the main listener refuses scrapes
// without the scrape token.
export async function serverMetrics(): Promise<Record<string, number>> {
  const res = await fetch(`http://127.0.0.1:${live.metricsPort}/metrics`);
  if (!res.ok) throw new Error(`metrics listener answered ${res.status}`);
  return parseMetrics(await res.text());
}
