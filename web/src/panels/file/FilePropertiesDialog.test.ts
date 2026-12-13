import { describe, expect, it } from "vitest";
import { flushPromises, mount } from "@vue/test-utils";
import FilePropertiesDialog from "./FilePropertiesDialog.vue";

const entry = {
  name: "run.sh",
  path: "/srv/run.sh",
  isDir: false,
  size: 2048,
  mode: "-rw-r--r--",
  owner: "root",
  group: "staff",
};

function mountDialog(canChown = true) {
  return mount(FilePropertiesDialog, {
    props: { entry, canChmod: true, canChown, visible: true },
    attachTo: document.body,
  });
}

function body(selector: string): HTMLElement {
  return document.body.querySelector(selector) as HTMLElement;
}

describe("FilePropertiesDialog", () => {
  it("applies only what changed: a mode bit and the owner", async () => {
    const w = mountDialog();
    await flushPromises();
    expect(document.body.textContent).toContain("2.0 KiB");
    body('input[aria-label="Owner execute"]').click();
    const owner = document.body.querySelectorAll<HTMLInputElement>(
      'input[placeholder="name or id"]',
    )[0]!;
    owner.value = "deploy";
    owner.dispatchEvent(new Event("input"));
    await flushPromises();
    expect(document.body.textContent).toContain("0744");
    body("form").dispatchEvent(new Event("submit"));
    expect(w.emitted("apply")?.[0]).toEqual([
      { mode: "0744", owner: "deploy" },
    ]);
    w.unmount();
  });

  it("is read-only for ownership when the backend cannot change it", async () => {
    const w = mountDialog(false);
    await flushPromises();
    const owner = document.body.querySelector<HTMLInputElement>(
      'input[placeholder="name or id"]',
    )!;
    expect(owner.disabled).toBe(true);
    w.unmount();
  });
});
