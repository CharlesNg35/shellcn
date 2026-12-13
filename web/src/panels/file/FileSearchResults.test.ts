import { describe, expect, it } from "vitest";
import { mount } from "@vue/test-utils";
import FileSearchResults from "./FileSearchResults.vue";

const result = {
  items: [
    { name: "b.conf", path: "/srv/x/b.conf", isDir: false, size: 2 },
    { name: "a", path: "/srv/a", isDir: true },
  ],
  scanned: 3,
};

describe("FileSearchResults", () => {
  it("is one tab stop that arrows move through and Enter acts on", async () => {
    const w = mount(FileSearchResults, {
      props: { term: "x", root: "/srv", running: false, error: null, result },
      attachTo: document.body,
    });
    const options = () => w.findAll('[role="option"]');
    expect(options().map((o) => o.attributes("tabindex"))).toEqual(["0", "-1"]);
    (options()[0]!.element as HTMLElement).focus();
    await options()[0]!.trigger("keydown", { key: "ArrowDown" });
    expect(document.activeElement).toBe(options()[1]!.element);
    await options()[1]!.trigger("keydown", { key: "Enter" });
    expect(w.emitted("reveal")?.[0]?.[0]).toMatchObject({
      path: "/srv/x/b.conf",
    });
    await options()[0]!.trigger("keydown", { key: " " });
    expect(w.emitted("open")?.[0]?.[0]).toMatchObject({ path: "/srv/a" });
    w.unmount();
  });
});
