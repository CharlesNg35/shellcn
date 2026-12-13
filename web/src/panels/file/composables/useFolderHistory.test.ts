import { beforeEach, describe, expect, it } from "vitest";
import { createPinia, setActivePinia } from "pinia";
import { ref } from "vue";
import { useFolderHistory } from "./useFolderHistory";

beforeEach(() => {
  localStorage.clear();
  setActivePinia(createPinia());
});

describe("useFolderHistory", () => {
  it("goes back and forward like a browser and drops forward on a new visit", () => {
    const cwd = ref("/a");
    const h = useFolderHistory(() => "c1", cwd);
    const go = (to: string) => {
      h.visit(cwd.value, to);
      cwd.value = to;
    };
    go("/b");
    go("/c");
    expect(h.canGoBack.value).toBe(true);
    cwd.value = h.takeBack()!;
    expect(cwd.value).toBe("/b");
    expect(h.canGoForward.value).toBe(true);
    cwd.value = h.takeForward()!;
    expect(cwd.value).toBe("/c");
    cwd.value = h.takeBack()!;
    go("/d");
    expect(h.canGoForward.value).toBe(false);
    expect(h.takeBack()).toBe("/b");
  });

  it("remembers recent and bookmarked folders per connection", () => {
    const cwd = ref("/srv");
    const one = useFolderHistory(() => "c1", cwd);
    one.remember("/etc");
    one.remember("/srv");
    one.toggleBookmark();
    expect(one.recentFolders.value).toEqual(["/etc"]);
    expect(one.bookmarked.value).toBe(true);

    const other = useFolderHistory(() => "c2", cwd);
    expect(other.bookmarkedFolders.value).toEqual([]);
    expect(other.recentFolders.value).toEqual([]);
    one.toggleBookmark();
    expect(one.bookmarked.value).toBe(false);
  });
});
