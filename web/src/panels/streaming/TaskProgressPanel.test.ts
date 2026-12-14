import { beforeEach, describe, expect, it, vi } from "vitest";
import { flushPromises, mount } from "@vue/test-utils";
import { ref } from "vue";
import { createPinia, setActivePinia } from "pinia";
import { closeScopeKey } from "../core/closeGuard";
import { useDockStore } from "@/stores/dock";
import TaskProgressPanel from "./TaskProgressPanel.vue";
import { nextAnimationFrame } from "../../test/animationFrame";
import { phaseOf } from "./taskState";
import { useVirtualLayout } from "@/test/virtualLayout";

useVirtualLayout("log-viewport", 300);

const mocks = vi.hoisted(() => ({
  runAction: vi.fn(),
  reconnect: vi.fn(),
  toast: vi.fn(),
  frame: undefined as ((data: string) => void) | undefined,
  status: undefined as { value: string } | undefined,
}));

vi.mock("../../api/dataSource", () => ({
  runAction: mocks.runAction,
}));

vi.mock("../../composables/useConfirmAction", () => ({
  useConfirmAction: () => ({
    confirmDanger: (options: { accept: () => unknown }) => {
      if (window.confirm("confirm")) void options.accept();
    },
  }),
}));

vi.mock("primevue/usetoast", () => ({
  useToast: () => ({ add: mocks.toast }),
}));

vi.mock("../../composables/useStream", () => ({
  useStream: (
    _connectionId: string,
    _source: unknown,
    _ctx: unknown,
    onFrame?: (data: string) => void,
  ) => {
    mocks.frame = onFrame;
    const status = ref("open");
    mocks.status = status;
    return { status, error: ref(null), reconnect: mocks.reconnect };
  },
}));

const resource = { kind: "job", name: "backup", uid: "job/backup" };

function mountPanel() {
  return mount(TaskProgressPanel, {
    props: {
      connectionId: "c1",
      source: { routeId: "x.task", method: "WS" },
      config: {
        title: "Backup",
        cancelRouteId: "x.task.cancel",
        retryRouteId: "x.task.retry",
      },
      resource,
    },
    global: { stubs: { StreamStatusBar: true } },
  });
}

async function send(...frames: unknown[]): Promise<void> {
  for (const frame of frames) {
    mocks.frame?.(typeof frame === "string" ? frame : JSON.stringify(frame));
  }
  await nextAnimationFrame();
  await flushPromises();
}

function toasts(): { severity: string; summary: string; detail?: string }[] {
  return mocks.toast.mock.calls.map((call) => call[0]);
}

beforeEach(() => {
  mocks.runAction.mockReset();
  mocks.reconnect.mockReset();
  mocks.toast.mockReset();
  vi.stubGlobal(
    "confirm",
    vi.fn(() => true),
  );
});

describe("TaskProgressPanel", () => {
  it("renders status, determinate progress and output lines", async () => {
    const w = mountPanel();
    await send(
      { status: "Copying", percent: 42, line: "copying data" },
      "plain output",
    );
    expect(w.get('[data-test="task-status"]').text()).toBe("Copying");
    expect(w.text()).toContain("42%");
    expect(w.text()).toContain("copying data");
    expect(w.text()).toContain("plain output");
    expect(w.find('[data-test="task-retry"]').exists()).toBe(false);
    expect(w.find('[data-test="task-cancel"]').exists()).toBe(true);
  });

  it("confirms before cancelling and reports the outcome", async () => {
    mocks.runAction.mockResolvedValue({});
    const w = mountPanel();
    await send({ status: "Running", progress: 10 });
    await w.get('[data-test="task-cancel"]').trigger("click");
    await flushPromises();
    expect(window.confirm).toHaveBeenCalled();
    expect(mocks.runAction).toHaveBeenCalledWith(
      "c1",
      "x.task.cancel",
      { resource },
      {},
      {},
      "POST",
    );
    expect(toasts().map((t) => t.summary)).toContain("Cancellation requested");
  });

  it("does nothing when the cancel confirmation is declined", async () => {
    vi.stubGlobal(
      "confirm",
      vi.fn(() => false),
    );
    const w = mountPanel();
    await w.get('[data-test="task-cancel"]').trigger("click");
    await flushPromises();
    expect(mocks.runAction).not.toHaveBeenCalled();
  });

  it("toasts a failed cancel instead of throwing", async () => {
    mocks.runAction.mockRejectedValue(new Error("task already finished"));
    const w = mountPanel();
    await w.get('[data-test="task-cancel"]').trigger("click");
    await flushPromises();
    expect(toasts()).toContainEqual(
      expect.objectContaining({
        severity: "error",
        summary: "Could not cancel the task",
        detail: "task already finished",
      }),
    );
  });

  it("finishes on a success status: full bar, no cancel, one toast", async () => {
    const w = mountPanel();
    await send({ status: "running", percent: 90 }, { status: "done" });
    await send({ line: "late line" });
    expect(w.get('[data-test="task-status"]').text()).toBe("Completed");
    expect(w.get('[data-test="task-outcome"]').text()).toContain("completed");
    expect(w.text()).toContain("100%");
    expect(w.find('[data-test="task-cancel"]').exists()).toBe(false);
    expect(w.find('[data-test="task-retry"]').exists()).toBe(false);
    expect(toasts().filter((t) => t.severity === "success")).toHaveLength(1);
  });

  it("shows a failure with its error and offers retry, which restarts the stream", async () => {
    mocks.runAction.mockResolvedValue({});
    const w = mountPanel();
    await send({ error: "disk full" });
    expect(w.get('[data-test="task-status"]').text()).toBe("Failed");
    expect(w.get('[data-test="task-outcome"]').text()).toContain("disk full");
    expect(toasts()).toContainEqual(
      expect.objectContaining({ severity: "error", summary: "Backup failed" }),
    );

    await w.get('[data-test="task-retry"]').trigger("click");
    await flushPromises();
    expect(mocks.runAction).toHaveBeenCalledWith(
      "c1",
      "x.task.retry",
      { resource },
      {},
      {},
      "POST",
    );
    expect(mocks.reconnect).toHaveBeenCalledTimes(1);
    expect(w.get('[data-test="task-status"]').text()).toBe("Running");
    expect(w.find('[data-test="task-outcome"]').exists()).toBe(false);
  });

  it("tells the dock its item failed, and that a retry runs again", async () => {
    setActivePinia(createPinia());
    const dock = useDockStore();
    dock.open("c1", {
      id: "x.pull:alpine",
      title: "Pull",
      panel: "task_progress",
      source: { routeId: "x.task", method: "WS" },
    });
    mocks.runAction.mockResolvedValue({});
    const w = mount(TaskProgressPanel, {
      props: {
        connectionId: "c1",
        source: { routeId: "x.task", method: "WS" },
        config: { title: "Pull", retryRouteId: "x.task.retry" },
        resource,
      },
      global: {
        stubs: { StreamStatusBar: true },
        provide: { [closeScopeKey]: () => "dock:c1:x.pull:alpine" },
      },
    });
    const item = () => dock.state("c1").items[0];
    await send({ error: "denied" });
    expect(item().failed).toBe(true);
    await w.get('[data-test="task-retry"]').trigger("click");
    await flushPromises();
    expect(item().failed).toBeUndefined();
  });

  it("shows no Disconnected bar once a finished task closes its stream", async () => {
    const w = mountPanel();
    await send({ status: "done" });
    mocks.status!.value = "closed";
    await flushPromises();
    expect(w.find("stream-status-bar-stub").exists()).toBe(false);
  });

  it("marks a stream that closes without a final status as ended", async () => {
    const w = mountPanel();
    await send({ status: "running" });
    mocks.status!.value = "closed";
    await flushPromises();
    expect(w.get('[data-test="task-status"]').text()).toBe("Stream ended");
    expect(w.find('[data-test="task-cancel"]').exists()).toBe(false);
    expect(w.find('[data-test="task-retry"]').exists()).toBe(true);
    expect(w.find("stream-status-bar-stub").exists()).toBe(true);
  });

  it.each([
    ["Succeeded", "succeeded"],
    ["CANCELED", "cancelled"],
    ["error", "failed"],
    ["Pulling layers", "running"],
  ])("maps status %s to %s", (status, phase) => {
    expect(phaseOf(status)).toBe(phase);
  });
});
