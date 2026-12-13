import { beforeEach, describe, expect, it, vi } from "vitest";
import { effectScope, nextTick, ref } from "vue";
import { createPinia, setActivePinia } from "pinia";
import { folderKey, useShellFolderStore } from "@/stores/shellFolders";
import { cleanupConnection } from "@/stores/connectionCleanup";
import { useFollowShell } from "./useFollowShell";

const box = { kind: "container", name: "web", uid: "c-web" };
const key = folderKey("c1", box);
const local = (path: string) => ({ host: "", path });

function setup(idle = ref(true)) {
  const cwd = ref("/");
  const go = vi.fn((path: string) => {
    cwd.value = path;
  });
  const scope = effectScope();
  const follow = scope.run(() =>
    useFollowShell({
      connectionId: () => "c1",
      resource: () => box,
      cwd,
      go,
      canMove: () => idle.value,
    }),
  )!;
  return { follow, go, cwd, scope, idle };
}

beforeEach(() => {
  localStorage.clear();
  setActivePinia(createPinia());
});

describe("useFollowShell", () => {
  it("is offered once a shell on the same resource reports a folder", async () => {
    const { follow } = setup();
    const store = useShellFolderStore();
    store.report(folderKey("c1", null), local("/elsewhere"));
    expect(follow.reported.value).toBe(false);
    store.report(key, local("/srv/app"));
    await nextTick();
    expect(follow.folder.value).toBe("/srv/app");
  });

  it("moves only while following, and follows each new folder", async () => {
    const { follow, go } = setup();
    const store = useShellFolderStore();
    store.report(key, local("/srv/app"));
    await nextTick();
    expect(go).not.toHaveBeenCalled();

    follow.following.value = true;
    await nextTick();
    expect(go).toHaveBeenLastCalledWith("/srv/app");

    store.report(key, { host: "localhost", path: "/var/log" });
    await nextTick();
    expect(go).toHaveBeenLastCalledWith("/var/log");
    expect(go).toHaveBeenCalledTimes(2);
  });

  it("never follows a folder another machine reports", async () => {
    const { follow, go } = setup();
    follow.following.value = true;
    useShellFolderStore().report(key, { host: "evil.example", path: "/etc" });
    await nextTick();
    expect(go).not.toHaveBeenCalled();
    expect(follow.remoteHost.value).toBe("evil.example");
  });

  it("pauses while the terminal is on another host and resumes when it is back", async () => {
    const { follow, go } = setup();
    const store = useShellFolderStore();
    follow.following.value = true;
    store.report(key, local("/home/ops"));
    await nextTick();
    expect(go).toHaveBeenLastCalledWith("/home/ops");

    store.report(key, { host: "db01", path: "/var/lib/mysql" });
    await nextTick();
    expect(follow.remoteHost.value).toBe("db01");
    expect(go).toHaveBeenCalledTimes(1);

    store.report(key, local("/srv"));
    await nextTick();
    expect(follow.remoteHost.value).toBeNull();
    expect(go).toHaveBeenLastCalledWith("/srv");
    expect(follow.following.value).toBe(true);
  });

  it("applies the latest folder once the pane is idle again", async () => {
    const idle = ref(false);
    const { follow, go } = setup(idle);
    const store = useShellFolderStore();
    follow.following.value = true;
    store.report(key, local("/srv/app"));
    store.report(key, local("/srv/app/logs"));
    await nextTick();
    expect(go).not.toHaveBeenCalled();
    idle.value = true;
    await nextTick();
    expect(go).toHaveBeenCalledTimes(1);
    expect(go).toHaveBeenCalledWith("/srv/app/logs");
  });

  it("hints once, until followed or dismissed", async () => {
    const first = setup();
    useShellFolderStore().report(key, local("/srv"));
    await nextTick();
    expect(first.follow.hint.value).toBe(true);
    first.follow.dismissHint();
    await nextTick();
    expect(first.follow.hint.value).toBe(false);
    expect(setup().follow.hint.value).toBe(false);
  });

  it("forgets a deleted connection's folders", async () => {
    const { follow } = setup();
    useShellFolderStore().report(key, local("/srv/app"));
    cleanupConnection("c1");
    await nextTick();
    expect(follow.reported.value).toBe(false);
  });
});
