import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { createPinia, setActivePinia } from "pinia";
import { nextTick } from "vue";
import { clampLiveBudget, useLiveBudgetStore } from "./liveBudget";
import { onLifecycleNotice, type LifecycleNotice } from "./lifecycleNotices";
import {
  DEFAULT_LIVE_SESSION_BUDGET,
  MAX_LIVE_SESSION_BUDGET,
  MIN_LIVE_SESSION_BUDGET,
} from "./sessionLimits";

let notices: LifecycleNotice[];
let stop: () => void;

beforeEach(() => {
  localStorage.clear();
  setActivePinia(createPinia());
  notices = [];
  stop = onLifecycleNotice((n) => notices.push(n));
});
afterEach(() => stop());

function fill(count: number, evicted: string[]) {
  const budget = useLiveBudgetStore();
  for (let i = 0; i < count; i += 1) {
    budget.register(`k${i}`, {
      title: `Tab ${i}`,
      evict: () => evicted.push(`k${i}`),
    });
  }
  return budget;
}

describe("live session budget", () => {
  it("defaults to the documented budget and clamps settings", () => {
    expect(useLiveBudgetStore().limit).toBe(DEFAULT_LIVE_SESSION_BUDGET);
    expect(clampLiveBudget(0)).toBe(MIN_LIVE_SESSION_BUDGET);
    expect(clampLiveBudget(10_000)).toBe(MAX_LIVE_SESSION_BUDGET);
    expect(clampLiveBudget("nope")).toBe(DEFAULT_LIVE_SESSION_BUDGET);
  });

  it("evicts the least recently used session and tells the user", () => {
    const evicted: string[] = [];
    const budget = useLiveBudgetStore();
    budget.limit = 3;
    fill(3, evicted);
    budget.setVisible("k0", "h", true);
    budget.setVisible("k0", "h", false);
    budget.register("k3", { title: "Tab 3", evict: () => evicted.push("k3") });

    expect(evicted).toEqual(["k1"]);
    expect(budget.count).toBe(3);
    expect(notices).toHaveLength(1);
    expect(notices[0].summary).toContain("Tab 1");
  });

  it("never evicts visible or pinned sessions", () => {
    const evicted: string[] = [];
    const budget = useLiveBudgetStore();
    budget.limit = 2;
    fill(2, evicted);
    budget.setVisible("k0", "h", true);
    budget.setPinned("k1", "h", true);
    budget.register("k2", { title: "Tab 2", evict: () => evicted.push("k2") });

    expect(evicted).toEqual([]);
    expect(budget.count).toBe(3);

    budget.setPinned("k1", "h", false);
    budget.enforce();
    expect(evicted).toEqual(["k1"]);
  });

  it("protects the session that is being opened", () => {
    const evicted: string[] = [];
    const budget = useLiveBudgetStore();
    budget.limit = 2;
    fill(3, evicted);
    expect(evicted).toEqual(["k0"]);
  });

  it("enforces a lowered limit right away", async () => {
    const evicted: string[] = [];
    const budget = fill(5, evicted);
    budget.limit = 2;
    await nextTick();
    expect(evicted).toEqual(["k0", "k1", "k2"]);
    expect(localStorage.getItem("shellcn:live-session-budget")).toBe("2");
  });

  it("forgets unregistered sessions", () => {
    const evict = vi.fn();
    const budget = useLiveBudgetStore();
    budget.register("a", { evict });
    budget.unregister("a");
    expect(budget.has("a")).toBe(false);
    expect(budget.count).toBe(0);
  });
});
