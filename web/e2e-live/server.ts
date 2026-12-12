import { readFileSync, readdirSync } from "node:fs";
import { resolve } from "node:path";
import { live } from "./env";

export interface ServerProbe {
  pid: number;
  rssBytes: number;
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

// The server exposes no Go runtime metrics, so process health comes from
// /proc (RSS, OS threads, fds) plus the app gauges on /metrics.
export async function probeServer(): Promise<ServerProbe> {
  const pid = serverPid();
  const status = procStatus(pid);
  const res = await fetch(`http://127.0.0.1:${live.serverPort}/metrics`);
  return {
    pid,
    rssBytes: Number(status.VmRSS?.replace(/\s*kB$/, "") ?? 0) * 1024,
    threads: Number(status.Threads ?? 0),
    openFds: openFds(pid),
    metrics: parseMetrics(await res.text()),
  };
}
