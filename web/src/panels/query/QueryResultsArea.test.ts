import { describe, expect, it, vi } from "vitest";
import { mount } from "@vue/test-utils";
import QueryResultsArea from "./QueryResultsArea.vue";
import type { StatementResult } from "./queryResults";

vi.mock("@/composables/useNotify", () => ({
  useNotify: () => ({ success: vi.fn(), error: vi.fn(), warn: vi.fn() }),
}));

function area(results: StatementResult[]) {
  return mount(QueryResultsArea, {
    props: {
      results,
      failure: null,
      plan: null,
      running: false,
      runningFor: "",
      exportable: false,
      label: "Results",
      emptyText: "",
      active: "r0",
    },
  });
}

describe("QueryResultsArea", () => {
  it("shows a statement's warning beside its result", () => {
    const w = area([
      {
        statement: "COMMIT",
        columns: [],
        rows: [],
        commandTag: "ROLLBACK",
        warning: "The rest of the previous read failed: ERROR: boom",
      },
    ]);
    expect(w.get('[data-test="query-result-warning"]').text()).toBe(
      "The rest of the previous read failed: ERROR: boom",
    );
    expect(w.get('[data-test="query-result-summary"]').text()).toContain(
      "ROLLBACK",
    );
  });

  it("shows no warning for a result without one", () => {
    const w = area([{ statement: "SELECT 1", columns: [], rows: [] }]);
    expect(w.find('[data-test="query-result-warning"]').exists()).toBe(false);
  });
});
