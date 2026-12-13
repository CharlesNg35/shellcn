import { describe, it, expect, beforeEach, afterEach, vi } from "vitest";
import { mount, flushPromises } from "@vue/test-utils";
import { setActivePinia, createPinia } from "pinia";
import { installFetch } from "@/test/fetchMock";
import { seedConnection } from "@/test/seedConnection";
import TablePanel from "./TablePanel.vue";
import type { Column } from "@/types/projection";

const columns: Column[] = [{ key: "id", label: "ID" }];
const TOTAL = 2500;
let urls: URL[] = [];

beforeEach(() => {
  localStorage.clear();
  setActivePinia(createPinia());
  seedConnection();
  urls = [];
  installFetch((url) => {
    const u = new URL(url, "http://h");
    urls.push(u);
    const at = Number(u.searchParams.get("cursor") || 0);
    const limit = Number(u.searchParams.get("limit"));
    const n = Math.max(0, Math.min(limit, TOTAL - at));
    const items = Array.from({ length: n }, (_, i) => ({ id: at + i }));
    return {
      body: {
        items,
        nextCursor: at + n < TOTAL ? String(at + n) : "",
        total: TOTAL,
      },
    };
  });
});
afterEach(() => {
  document.body.innerHTML = "";
  vi.unstubAllGlobals();
});

describe("TablePanel load all", () => {
  it("streams every page into one grid and returns to pages", async () => {
    const w = mount(TablePanel, {
      attachTo: document.body,
      props: {
        connectionId: "c1",
        source: { routeId: "t.rows" },
        config: { columns },
      },
    });
    await flushPromises();
    expect(urls).toHaveLength(1);

    await w.get('[data-test="table-load-all-start"]').trigger("click");
    await flushPromises();
    expect(
      urls.slice(1).map((u) => u.searchParams.get("cursor") ?? ""),
    ).toEqual(["", "1000", "2000"]);
    expect(
      urls.slice(1).every((u) => u.searchParams.get("limit") === "1000"),
    ).toBe(true);
    expect(w.get('[data-test="table-load-all-status"]').text()).toBe(
      "All 2,500 rows",
    );
    expect(w.find(".p-paginator, [data-pc-name='paginator']").exists()).toBe(
      false,
    );

    await w.get('[data-test="table-load-all-pages"]').trigger("click");
    await flushPromises();
    expect(w.find('[data-test="table-load-all"]').exists()).toBe(false);
    expect(urls.at(-1)!.searchParams.get("cursor") ?? "").toBe("");
    w.unmount();
  });
});
