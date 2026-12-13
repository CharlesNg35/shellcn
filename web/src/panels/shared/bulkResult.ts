import { shallowRef } from "vue";
import type { Noun } from "@/types/projection";

export interface BulkTargetOutcome {
  name: string;
  error?: string;
  // kind classifies a failure ("Not found"), shown beside its message.
  kind?: string;
}

export interface BulkResult {
  // title names the run, e.g. "Terminate 3 sessions".
  title: string;
  noun: Noun;
  outcomes: BulkTargetOutcome[];
}

// The bar that ran a bulk action usually unmounts with the selection it acted
// on, so the per-target results live app-wide and one dialog shows them.
export const bulkResult = shallowRef<BulkResult | null>(null);

export function showBulkResult(result: BulkResult): void {
  bulkResult.value = result;
}
