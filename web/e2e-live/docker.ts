import { execFileSync } from "node:child_process";
import { live } from "./env";

export function docker(...args: string[]): string {
  return execFileSync("docker", args, {
    encoding: "utf8",
    stdio: ["ignore", "pipe", "pipe"],
    timeout: 120_000,
  }).trim();
}

export function targetContainer(service: string): string {
  return `${live.composeProject}-${service}-1`;
}

export const liveNetwork = `${live.composeProject}-net`;
export const slotLabel = `shellcn.live.slot=${live.slot}`;
