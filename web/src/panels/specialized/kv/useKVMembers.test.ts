import { describe, expect, it, vi } from "vitest";
import { effectScope, nextTick, ref } from "vue";
import { flushPromises } from "@vue/test-utils";

const fetchDoc = vi.fn();
vi.mock("@/api/dataSource", () => ({
  fetchDoc: (...args: unknown[]) => fetchDoc(...args),
  runFormAction: vi.fn(),
}));

const { useKVMembers } = await import("./useKVMembers");

describe("useKVMembers", () => {
  it("keeps the member filter when the same key arrives as a new object", async () => {
    fetchDoc.mockResolvedValue({ items: [], total: 0 });
    const keyParams = ref<Record<string, string> | null>({ key: "scores" });
    const scope = effectScope();
    const m = scope.run(() =>
      useKVMembers({
        connectionId: () => "c1",
        ctx: () => ({}),
        routes: ref({ list: "kv.members" }),
        keyParams,
        type: ref("zset"),
        guard: async () => {},
      }),
    )!;
    await flushPromises();
    const reads = fetchDoc.mock.calls.length;

    m.match.value = "top";
    keyParams.value = { key: "scores" };
    await nextTick();
    expect(m.match.value).toBe("top");
    expect(fetchDoc.mock.calls.length).toBe(reads);

    keyParams.value = { key: "other" };
    await nextTick();
    expect(m.match.value).toBe("");
    scope.stop();
  });
});
