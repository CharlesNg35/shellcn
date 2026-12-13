export type TaskPhase =
  | "running"
  | "succeeded"
  | "failed"
  | "cancelled"
  | "ended";

export interface TaskFrame {
  status?: string;
  message?: string;
  line?: string;
  progress?: number;
  percent?: number;
  error?: string;
}

const PHASES: Record<string, TaskPhase> = {
  done: "succeeded",
  complete: "succeeded",
  completed: "succeeded",
  success: "succeeded",
  succeeded: "succeeded",
  successful: "succeeded",
  finished: "succeeded",
  ok: "succeeded",
  failed: "failed",
  failure: "failed",
  error: "failed",
  errored: "failed",
  cancelled: "cancelled",
  canceled: "cancelled",
  aborted: "cancelled",
  stopped: "cancelled",
};

export function phaseOf(status: string | undefined): TaskPhase {
  return (status && PHASES[status.trim().toLowerCase()]) || "running";
}

export function isTerminal(phase: TaskPhase): boolean {
  return phase !== "running";
}

export function parseTaskFrame(frame: string): TaskFrame | null {
  if (!frame.startsWith("{")) return null;
  try {
    const parsed: unknown = JSON.parse(frame);
    return parsed && typeof parsed === "object" ? (parsed as TaskFrame) : null;
  } catch {
    return null;
  }
}

export function framePercent(frame: TaskFrame): number | null {
  const value =
    typeof frame.percent === "number" ? frame.percent : frame.progress;
  return typeof value === "number" && Number.isFinite(value)
    ? Math.max(0, Math.min(100, value))
    : null;
}

export const phaseLabel: Record<TaskPhase, string> = {
  running: "Running",
  succeeded: "Completed",
  failed: "Failed",
  cancelled: "Cancelled",
  ended: "Stream ended",
};
