import { shallowRef } from "vue";
import type { Noun } from "@/types/projection";

export interface BulkTargetOutcome {
  name: string;
  error?: string;
  // kind classifies a failure ("Not found"), shown beside its message.
  kind?: string;
}

export interface BulkResult {
  connectionId: string;
  // title names the run, e.g. "Terminate 3 sessions".
  title: string;
  noun: Noun;
  outcomes: BulkTargetOutcome[];
}

// The bar that ran a bulk action usually unmounts with the selection it acted
// on, so the per-target results live app-wide and one dialog shows them.
export const bulkResult = shallowRef<BulkResult | null>(null);

// lastBulkResult keeps the latest run with failures reachable after its toast
// expires, until the next action starts.
export const lastBulkResult = shallowRef<BulkResult | null>(null);

export function showBulkResult(result: BulkResult): void {
  bulkResult.value = result;
}

export function keepBulkResult(result: BulkResult): void {
  lastBulkResult.value = result;
}

export function forgetBulkResult(): void {
  lastBulkResult.value = null;
}
