import { beforeEach, describe, expect, it } from "vitest";
import { nextTick } from "vue";
import { createPinia, setActivePinia } from "pinia";
import { useAuthStore } from "../stores/auth";
import { resetSession } from "../stores/session";
import {
  dropLegacy,
  USER_STORAGE_PREFIX,
  useUserStorage,
} from "./useUserStorage";

function signIn(id: string): void {
  useAuthStore().user = { id, username: id, roles: [] };
}

async function signOut(): Promise<void> {
  useAuthStore().user = null;
  resetSession();
  await nextTick();
}

const keysOf = (id: string) =>
  Object.keys(localStorage).filter((k) =>
    k.startsWith(`${USER_STORAGE_PREFIX}${id}:`),
  );

beforeEach(() => {
  localStorage.clear();
  setActivePinia(createPinia());
});

describe("useUserStorage", () => {
  it("never shows one user's values to the next", async () => {
    signIn("alice");
    const pref = useUserStorage<Record<string, string>>("pref", {});
    pref.value = { "conn-1": "low" };
    await nextTick();
    expect(keysOf("alice")).toHaveLength(1);

    signIn("bob");
    await nextTick();
    expect(pref.value).toEqual({});
    expect(keysOf("alice")).toHaveLength(0);
    expect(useUserStorage<Record<string, string>>("pref", {}).value).toEqual(
      {},
    );
  });

  it("leaves nothing of a user behind after sign-out", async () => {
    signIn("alice");
    const pref = useUserStorage<string[]>("recent", []);
    pref.value = ["conn-1", "conn-2"];
    await nextTick();
    await signOut();
    expect(Object.keys(localStorage)).toEqual([]);

    signIn("bob");
    await nextTick();
    expect(pref.value).toEqual([]);
  });

  it("keeps a user's values across a reload", async () => {
    signIn("alice");
    useUserStorage<number>("size", 1).value = 7;
    await nextTick();
    setActivePinia(createPinia());
    signIn("alice");
    expect(useUserStorage<number>("size", 1).value).toBe(7);
  });

  it("gives a browser-wide legacy value to the first user and removes it", async () => {
    localStorage.setItem(
      "old.recent",
      JSON.stringify({ alice: ["c1"], bob: ["c2"] }),
    );
    const legacy = {
      key: "old.recent",
      read: (v: unknown, id: string) =>
        (v as Record<string, string[]>)[id] ?? undefined,
    };
    signIn("alice");
    expect(useUserStorage<string[]>("recent", [], legacy).value).toEqual([
      "c1",
    ]);
    expect(localStorage.getItem("old.recent")).toBeNull();
    signIn("bob");
    await nextTick();
    expect(useUserStorage<string[]>("recent", [], legacy).value).toEqual([]);
  });

  it("deletes a legacy opt-in it must not hand on", () => {
    localStorage.setItem(
      "shellcn.desktop.clipboard-sync",
      JSON.stringify({ "conn-9": true }),
    );
    signIn("bob");
    const sync = useUserStorage<Record<string, boolean>>(
      "desktop.clipboard-sync",
      {},
      { key: "shellcn.desktop.clipboard-sync", read: dropLegacy },
    );
    expect(sync.value).toEqual({});
    expect(Object.keys(localStorage)).toEqual([]);
  });
});
