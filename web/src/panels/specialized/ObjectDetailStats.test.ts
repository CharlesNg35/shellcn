import { describe, expect, it } from "vitest";
import { mount } from "@vue/test-utils";
import { ColumnType } from "@/types/projection";
import ObjectDetailStats from "./ObjectDetailStats.vue";

describe("ObjectDetailStats", () => {
  it("shows KPI tiles with a usage meter against the declared limit", () => {
    const w = mount(ObjectDetailStats, {
      props: {
        record: {
          usage: 3.3112582781456954,
          threads_connected: 5,
          max_connections: 151,
          slow_queries: 12345,
          readOnly: "true",
        },
        fields: [
          {
            key: "usage",
            label: "Connections",
            type: ColumnType.Percent,
            usage: {
              usedKey: "threads_connected",
              totalKey: "max_connections",
              usedType: ColumnType.Number,
              totalType: ColumnType.Number,
              warnAt: 80,
            },
          },
          { key: "slow_queries", label: "Slow", type: ColumnType.Number },
          { key: "readOnly", label: "Read only", type: ColumnType.Bool },
        ],
      },
    });
    const tiles = w.findAll("[data-stat]");
    expect(tiles).toHaveLength(3);
    expect(tiles[0].text()).toContain("5");
    expect(tiles[0].text()).toContain("5 of 151");
    expect(tiles[0].text()).toContain("3.3%");
    expect(tiles[0].find('[role="progressbar"]').exists()).toBe(true);
    expect(tiles[1].text()).toContain("12,345");
    expect(tiles[2].find("[data-bool]").attributes("data-value")).toBe("true");
  });
});
