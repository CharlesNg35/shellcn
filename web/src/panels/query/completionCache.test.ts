import { describe, expect, it, vi } from "vitest";
import { cachedCatalog, catalogKey, forgetCatalogs } from "./completionCache";
import { resetSession } from "@/stores/session";
import type { CompletionCatalog } from "@/types/completion";

const catalog = (label: string): CompletionCatalog => ({
  items: [{ label, type: "table" }],
});

describe("completion catalog cache", () => {
  it("keeps users apart on the same connection and scope", async () => {
    const a = catalogKey("user-a", "conn", "completions", { db: "shop" });
    const b = catalogKey("user-b", "conn", "completions", { db: "shop" });
    expect(a).not.toBe(b);
    await cachedCatalog(a, () => Promise.resolve(catalog("secret_a")));
    const loadB = vi.fn(() => Promise.resolve(catalog("visible_b")));
    expect((await cachedCatalog(b, loadB)).items[0]!.label).toBe("visible_b");
    expect(loadB).toHaveBeenCalledOnce();
    forgetCatalogs();
  });

  it("drops every catalog when the session ends", async () => {
    const key = catalogKey("user-a", "conn", "completions", {});
    await cachedCatalog(key, () => Promise.resolve(catalog("secret_a")));
    resetSession();
    const reload = vi.fn(() => Promise.resolve(catalog("fresh")));
    expect((await cachedCatalog(key, reload)).items[0]!.label).toBe("fresh");
    expect(reload).toHaveBeenCalledOnce();
    forgetCatalogs();
  });

  it("forgets one connection's catalogs for every user", async () => {
    const mine = catalogKey("user-a", "conn", "completions", {});
    const other = catalogKey("user-a", "conn-2", "completions", {});
    await cachedCatalog(mine, () => Promise.resolve(catalog("a")));
    await cachedCatalog(other, () => Promise.resolve(catalog("b")));
    forgetCatalogs("conn");
    const reload = vi.fn(() => Promise.resolve(catalog("a2")));
    await cachedCatalog(mine, reload);
    const keep = vi.fn(() => Promise.resolve(catalog("b2")));
    expect((await cachedCatalog(other, keep)).items[0]!.label).toBe("b");
    expect(reload).toHaveBeenCalledOnce();
    expect(keep).not.toHaveBeenCalled();
    forgetCatalogs();
  });

  it("keeps per-table catalogs from pushing the main catalog out", async () => {
    const main = catalogKey("user-a", "conn", "completions", {});
    await cachedCatalog(main, () => Promise.resolve(catalog("main")));
    for (let i = 0; i < 300; i++) {
      const key = catalogKey("user-a", "conn", "completions", {
        relation: `public.t${i}`,
      });
      await cachedCatalog(
        key,
        () => Promise.resolve(catalog(`t${i}`)),
        Date.now(),
        "relation",
      );
    }
    const reload = vi.fn(() => Promise.resolve(catalog("main2")));
    expect((await cachedCatalog(main, reload)).items[0]!.label).toBe("main");
    expect(reload).not.toHaveBeenCalled();

    forgetCatalogs("conn");
    const relation = catalogKey("user-a", "conn", "completions", {
      relation: "public.t299",
    });
    const again = vi.fn(() => Promise.resolve(catalog("t299b")));
    await cachedCatalog(relation, again, Date.now(), "relation");
    expect(again).toHaveBeenCalledOnce();
    forgetCatalogs();
  });
});
