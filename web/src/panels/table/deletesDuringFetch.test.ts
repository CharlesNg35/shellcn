import { describe, expect, it } from "vitest";
import { createDeleteTracker } from "./deletesDuringFetch";

const uidOf = (r: { uid: string }) => r.uid;

describe("createDeleteTracker", () => {
  it("drops a row deleted while its page was fetched", () => {
    const deletes = createDeleteTracker();
    const window = deletes.open();
    deletes.record("b");
    expect(window.prune([{ uid: "a" }, { uid: "b" }], uidOf)).toEqual({
      items: [{ uid: "a" }],
      pruned: 1,
    });
  });

  it("keeps a row re-created under the same id during the fetch", () => {
    const deletes = createDeleteTracker();
    const window = deletes.open();
    deletes.record("data-volume");
    deletes.forget("data-volume");
    expect(window.prune([{ uid: "data-volume" }], uidOf)).toEqual({
      items: [{ uid: "data-volume" }],
      pruned: 0,
    });
  });

  it("ignores deletes recorded after the window closed", () => {
    const deletes = createDeleteTracker();
    const window = deletes.open();
    window.close();
    deletes.record("a");
    expect(window.prune([{ uid: "a" }], uidOf).pruned).toBe(0);
  });
});
