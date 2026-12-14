import { describe, expect, it, vi } from "vitest";
import {
  createStageRegistry,
  stageOverlayStyle,
  type StageHandle,
  type StageState,
} from "./stageRegistry";

interface Handle extends StageHandle {
  url: string;
}
type Entry = Handle & StageState & { builds: number };

function registry(max = 1) {
  const destroy = vi.fn();
  const stage = createStageRegistry<Handle, Entry>({
    max,
    signature: (h) => `${h.connectionId}:${h.url}`,
    create: (h, state) => ({ ...h, ...state, builds: 0 }),
    rebuild: (e) => {
      e.builds += 1;
    },
    destroy,
  });
  return { stage, destroy };
}

describe("createStageRegistry", () => {
  it("builds once, rebuilds only when the signature changes", () => {
    const { stage } = registry();
    stage.register({ key: "a", connectionId: "c", url: "/x" });
    stage.register({ key: "a", connectionId: "c", url: "/x" });
    expect(stage.get("a")?.builds).toBe(1);
    stage.register({ key: "a", connectionId: "c", url: "/y" });
    expect(stage.get("a")).toMatchObject({
      builds: 2,
      url: "/y",
      active: true,
    });
  });

  it("drops the least recently used inactive entries past the budget", () => {
    const { stage, destroy } = registry(2);
    for (const key of ["a", "b", "c"])
      stage.register({ key, connectionId: "c", url: key });
    stage.deactivate("b");
    stage.deactivate("a");
    expect(stage.list.value.map((e) => e.key)).toEqual(["a", "c"]);
    expect(destroy).toHaveBeenCalledWith(expect.objectContaining({ key: "b" }));
  });

  it("keeps a hidden entry's surface but forgets its slot on unregister", () => {
    const { stage } = registry(5);
    stage.register({ key: "a", connectionId: "c", url: "/" });
    stage.updateRect("a", { top: 1, left: 2, width: 3, height: 4 });
    stage.unregister("a");
    expect(stage.get("a")).toMatchObject({ active: false, rect: null });
    expect(stage.activate("a")?.active).toBe(true);
  });

  it("disposes one connection's entries, or all of them", () => {
    const { stage, destroy } = registry(5);
    stage.register({ key: "a", connectionId: "c1", url: "/" });
    stage.register({ key: "b", connectionId: "c2", url: "/" });
    stage.disposeConnection("c1");
    expect(stage.list.value.map((e) => e.key)).toEqual(["b"]);
    stage.clear();
    expect(stage.list.value).toEqual([]);
    expect(destroy).toHaveBeenCalledTimes(2);
  });
});

describe("stageOverlayStyle", () => {
  it("pins the surface over its slot and hides it click-through", () => {
    const rect = { top: 10, left: 20, width: 300, height: 200 };
    expect(stageOverlayStyle(rect, true)).toMatchObject({
      top: "10px",
      width: "300px",
      visibility: "visible",
      pointerEvents: "auto",
    });
    expect(stageOverlayStyle(null, false)).toMatchObject({
      top: "0px",
      visibility: "hidden",
      pointerEvents: "none",
    });
  });
});
