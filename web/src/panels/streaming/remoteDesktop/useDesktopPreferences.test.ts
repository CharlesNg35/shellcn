import { afterEach, describe, expect, it } from "vitest";
import { nextTick, ref } from "vue";
import { useDesktopPreferences } from "./useDesktopPreferences";

afterEach(() => localStorage.clear());

describe("desktop display preferences", () => {
  it("remembers scaling and quality per connection", () => {
    const canResize = ref(true);
    const lan = useDesktopPreferences(canResize, () => "lan");
    const remote = useDesktopPreferences(canResize, () => "branch-office");
    lan.quality.value = "high";
    remote.quality.value = "low";
    remote.scaleMode.value = "actual";
    expect(lan.quality.value).toBe("high");
    expect(lan.scaleMode.value).toBe("fit");
    expect(remote.quality.value).toBe("low");
    expect(remote.scaleMode.value).toBe("actual");
  });

  it("starts a connection without its own choice from the last one made", async () => {
    const canResize = ref(true);
    useDesktopPreferences(canResize, () => "a").quality.value = "low";
    await nextTick();
    expect(useDesktopPreferences(canResize, () => "new").quality.value).toBe(
      "low",
    );
  });

  it("keeps an earlier global choice and falls back from resize", () => {
    localStorage.setItem("shellcn.desktop.scale", "remote");
    const canResize = ref(false);
    const prefs = useDesktopPreferences(canResize, () => "x");
    expect(prefs.scaleMode.value).toBe("fit");
    canResize.value = true;
    expect(prefs.scaleMode.value).toBe("remote");
  });
});
