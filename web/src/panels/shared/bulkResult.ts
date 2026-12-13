import { shallowRef } from "vue";

export interface BulkTargetOutcome {
  name: string;
  error?: string;
}

export interface BulkResult {
  action: string;
  outcomes: BulkTargetOutcome[];
}

// The bar that ran a bulk action usually unmounts with the selection it acted
// on, so the per-target results live app-wide and one dialog shows them.
export const bulkResult = shallowRef<BulkResult | null>(null);

export function showBulkResult(result: BulkResult): void {
  bulkResult.value = result;
}
