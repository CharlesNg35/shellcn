import { beforeEach, describe, expect, it } from "vitest";
import { ref } from "vue";
import { createPinia, setActivePinia } from "pinia";
import { useAuthStore } from "@/stores/auth";
import type { DashboardCell } from "@/types/projection";
import { defaultLayout } from "./dashboardLayout";
import {
  dashboardLayoutStorageKey,
  useDashboardLayout,
} from "./useDashboardLayout";

const cells = ref([
  { key: "cpu", panel: "metrics" },
  { key: "net", panel: "metrics" },
] as DashboardCell[]);

function signIn(id: string): void {
  useAuthStore().user = { id } as never;
}

describe("useDashboardLayout", () => {
  beforeEach(() => {
    setActivePinia(createPinia());
    localStorage.clear();
  });

  it("remembers an arrangement per user and dashboard and forgets it on reset", () => {
    signIn("u1");
    const l = useDashboardLayout(ref("ssh::cpu:net"), cells);
    const moved = [
      { key: "net", x: 0, y: 0, w: 6, h: 20 },
      { key: "cpu", x: 6, y: 0, w: 6, h: 20 },
    ];
    l.save(moved);
    const key = dashboardLayoutStorageKey("u1", "ssh::cpu:net");
    expect(JSON.parse(localStorage.getItem(key)!)).toEqual(moved);
    expect(l.customized.value).toBe(true);
    expect(
      localStorage.getItem(dashboardLayoutStorageKey("u2", "ssh::cpu:net")),
    ).toBeNull();

    l.reset();
    expect(localStorage.getItem(key)).toBeNull();
    expect(l.layout.value).toEqual(defaultLayout(cells.value));
    expect(l.customized.value).toBe(false);
  });

  it("restores a saved arrangement and saves nothing without a user or id", () => {
    signIn("u1");
    localStorage.setItem(
      dashboardLayoutStorageKey("u1", "d"),
      JSON.stringify([{ key: "cpu", x: 6, y: 0, w: 6, h: 20 }]),
    );
    expect(useDashboardLayout(ref("d"), cells).layout.value[0]).toMatchObject({
      key: "cpu",
      x: 6,
    });

    const anonymous = useDashboardLayout(ref(null), cells);
    anonymous.save([{ key: "cpu", x: 3, y: 0, w: 6, h: 20 }]);
    expect(anonymous.persistent.value).toBe(false);
    expect(localStorage.length).toBe(1);
  });
});
