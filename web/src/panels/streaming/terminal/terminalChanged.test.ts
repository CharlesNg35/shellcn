import { beforeEach, describe, expect, it } from "vitest";
import { createPinia, setActivePinia } from "pinia";
import { useWorkspaceInvalidationStore } from "@/stores/workspaceInvalidation";
import { terminalChanged } from "./terminalChanged";

describe("terminalChanged", () => {
  beforeEach(() => setActivePinia(createPinia()));

  it("invalidates the stream's connection as a write", () => {
    const handle = terminalChanged(
      () => "c1",
      () => "redis.terminal",
    );
    const store = useWorkspaceInvalidationStore();

    expect(handle("")).toBe(true);

    expect(store.version("c1")).toBe(1);
    expect(store.version("c2")).toBe(0);
    expect(store.last("c1")).toMatchObject({
      routeId: "redis.terminal",
      risk: "write",
      source: "ui",
    });
  });
});
