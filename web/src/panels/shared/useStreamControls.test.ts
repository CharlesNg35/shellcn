import { computed } from "vue";
import { describe, expect, it, vi } from "vitest";
import type { DataSource, StreamControl } from "@/types/projection";
import { useStreamControls } from "./useStreamControls";

const fetchPage = vi.hoisted(() => vi.fn());
vi.mock("@/api/dataSource", () => ({ fetchPage }));

describe("useStreamControls", () => {
  it("offers fixed options without a request and selects the first", async () => {
    const controls = computed<StreamControl[]>(() => [
      {
        param: "stream",
        label: "Output",
        options: [
          { label: "stdout and stderr", value: "all" },
          { label: "stderr only", value: "stderr" },
        ],
      },
    ]);
    const c = useStreamControls("c1", controls, {});
    await c.load();

    expect(fetchPage).not.toHaveBeenCalled();
    expect(c.options.value.stream.map((o) => o.value)).toEqual([
      "all",
      "stderr",
    ]);
    expect(c.visible("stream")).toBe(true);

    c.values.stream = "stderr";
    const source: DataSource = { routeId: "r", params: { id: "x" } };
    c.applyTo(source);
    expect(source.params).toEqual({ id: "x", stream: "stderr" });
  });
});
