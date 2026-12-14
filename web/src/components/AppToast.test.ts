import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { mount, type VueWrapper } from "@vue/test-utils";
import { nextTick } from "vue";
import { createPinia, setActivePinia } from "pinia";
import ToastEventBus from "primevue/toasteventbus";
import AppToast from "./AppToast.vue";

let wrapper: VueWrapper | undefined;

async function toast(msg: Record<string, unknown>): Promise<void> {
  ToastEventBus.emit("add", msg);
  await nextTick();
  await nextTick();
}

function cards() {
  return wrapper!.findAll(".shell-toast");
}

beforeEach(() => {
  setActivePinia(createPinia());
  vi.useFakeTimers();
  wrapper = mount(AppToast, {
    attachTo: document.body,
    global: { stubs: { AppIcon: true } },
  });
});

afterEach(() => {
  wrapper?.unmount();
  vi.useRealTimers();
});

describe("AppToast", () => {
  it("collapses a repeat of a showing toast into one card with a count, keeping focus", async () => {
    const copied = { severity: "success", summary: "Copied", detail: "alpine" };
    await toast(copied);
    const id = cards()[0].attributes("data-toast-id");
    const dismiss = cards()[0].get('[aria-label="Dismiss"]');
    (dismiss.element as HTMLElement).focus();

    await toast(copied);
    await toast(copied);
    expect(cards()).toHaveLength(1);
    expect(cards()[0].attributes("data-toast-id")).toBe(id);
    const count = cards()[0].get('[data-test="toast-count"]');
    expect(count.text()).toBe("×3");
    expect(count.attributes("aria-hidden")).toBe("true");
    expect(document.activeElement).toBe(dismiss.element);
  });

  it("keeps toasts that differ in severity, text or action apart", async () => {
    await toast({ severity: "success", summary: "Copied", detail: "a" });
    await toast({ severity: "success", summary: "Copied", detail: "b" });
    await toast({ severity: "error", summary: "Copied", detail: "b" });
    await toast({
      severity: "error",
      summary: "Copied",
      detail: "b",
      action: { label: "Undo", run: () => {} },
    });
    expect(cards()).toHaveLength(4);
    expect(wrapper!.find('[data-test="toast-count"]').exists()).toBe(false);
  });

  it("restarts the toast's time on a repeat", async () => {
    const saved = { severity: "info", summary: "Saved", life: 3000 };
    await toast(saved);
    vi.advanceTimersByTime(2500);
    await toast(saved);
    vi.advanceTimersByTime(2500);
    await nextTick();
    expect(cards()).toHaveLength(1);
    vi.advanceTimersByTime(600 + 300);
    await nextTick();
    expect(cards()).toHaveLength(0);
  });

  it("starts a new card once the first has gone", async () => {
    const saved = { severity: "info", summary: "Saved", life: 1000 };
    await toast(saved);
    vi.advanceTimersByTime(1000 + 300);
    await nextTick();
    await toast(saved);
    expect(cards()).toHaveLength(1);
    expect(wrapper!.find('[data-test="toast-count"]').exists()).toBe(false);
  });
});

describe("AppToast text", () => {
  it("holds a toast's summary and detail exactly, with no stray whitespace", async () => {
    await toast({
      severity: "success",
      summary: "Exported 3 rows",
      detail: "d",
    });
    const [summary, detail] = cards()[0].findAll("p");
    expect(summary.element.textContent).toBe("Exported 3 rows");
    expect(detail.element.textContent).toBe("d");
  });
});
