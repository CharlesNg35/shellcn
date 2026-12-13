import { ITEM, countNoun } from "@/lib/plural";
import type { Action, PreviewOutcome } from "@/types/projection";
import type { BulkResult } from "./bulkResult";

const LISTED_SKIPS = 3;

export interface OutcomeReport {
  severity: "success" | "warn" | "error";
  summary: string;
  detail?: string;
  // result lists every item, for the details dialog, when some were skipped.
  result?: BulkResult;
}

function asOutcome(raw: unknown): PreviewOutcome {
  const o = (raw ?? {}) as Partial<PreviewOutcome>;
  return {
    ok: Boolean(o.ok),
    done: Array.isArray(o.done) ? o.done : [],
    skipped: Array.isArray(o.skipped) ? o.skipped : [],
  };
}

// isOutcome tells a per-item report ({ok, done, skipped}) from any other
// action result, so an action that partly succeeds is never shown as a plain
// success, whether or not it was previewed.
export function isOutcome(raw: unknown): boolean {
  if (!raw || typeof raw !== "object") return false;
  const o = raw as Record<string, unknown>;
  return typeof o.ok === "boolean" && Array.isArray(o.done);
}

// previewOutcome words a previewed action's per-item report: "Prune unused:
// 2 volumes deleted", or "Prune unused: 1 deleted, 1 skipped: now in use".
export function previewOutcome(
  action: Action,
  raw: unknown,
  connectionId: string,
): OutcomeReport {
  const { done, skipped = [] } = asOutcome(raw);
  const doneWord = action.preview?.done ?? "done";
  const noun = action.noun ?? ITEM;
  if (!skipped.length) {
    return {
      severity: "success",
      summary: `${action.label}: ${countNoun(done.length, noun)} ${doneWord}.`,
    };
  }
  const reasons = new Set(skipped.map((s) => s.reason));
  const why = reasons.size === 1 ? `: ${skipped[0]!.reason}` : "";
  const lines = skipped
    .slice(0, LISTED_SKIPS)
    .map((s) => `${s.name || s.id}: ${s.reason}`);
  if (skipped.length > LISTED_SKIPS)
    lines.push(`…and ${skipped.length - LISTED_SKIPS} more`);
  return {
    severity: done.length ? "warn" : "error",
    summary: `${action.label}: ${done.length} ${doneWord}, ${skipped.length} skipped${why}`,
    detail: lines.join("\n"),
    result: {
      connectionId,
      title: action.label,
      noun,
      outcomes: [
        ...done.map((name) => ({ name })),
        ...skipped.map((s) => ({ name: s.name || s.id, error: s.reason })),
      ],
    },
  };
}
