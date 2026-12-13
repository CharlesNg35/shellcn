import { beforeEach, describe, expect, it } from "vitest";
import { nextTick, ref } from "vue";
import { createPinia, setActivePinia } from "pinia";
import { useAuthStore } from "@/stores/auth";
import { useDesktopPreferences } from "./useDesktopPreferences";

function signIn(id: string): void {
  useAuthStore().user = { id, username: id, roles: [] };
}

beforeEach(() => {
  localStorage.clear();
  setActivePinia(createPinia());
  signIn("alice");
});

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

  it("keeps an earlier choice and falls back from resize", () => {
    useDesktopPreferences(ref(true), () => "y").scaleMode.value = "remote";
    const canResize = ref(false);
    const prefs = useDesktopPreferences(canResize, () => "x");
    expect(prefs.scaleMode.value).toBe("fit");
    canResize.value = true;
    expect(prefs.scaleMode.value).toBe("remote");
  });

  it("keeps one user's choices from the next user of the browser", async () => {
    const canResize = ref(true);
    const prefs = useDesktopPreferences(canResize, () => "lan");
    prefs.quality.value = "low";
    prefs.scaleMode.value = "actual";
    await nextTick();
    expect(JSON.stringify(localStorage)).toContain("lan");
    signIn("bob");
    await nextTick();
    expect(prefs.quality.value).toBe("balanced");
    expect(prefs.scaleMode.value).toBe("fit");
    expect(JSON.stringify(localStorage)).not.toContain("lan");
  });

  it("removes the old browser-wide scale and quality keys", () => {
    localStorage.setItem("shellcn.desktop.scale", '"actual"');
    localStorage.setItem("shellcn.desktop.quality", '"low"');
    const prefs = useDesktopPreferences(ref(true), () => "c");
    expect(prefs.scaleMode.value).toBe("fit");
    expect(localStorage.getItem("shellcn.desktop.scale")).toBeNull();
    expect(localStorage.getItem("shellcn.desktop.quality")).toBeNull();
  });
});
