import { describe, expect, it } from "vitest";
import { flushPromises, mount } from "@vue/test-utils";
import FileToolbar from "./FileToolbar.vue";

const props = {
  viewMode: "split" as const,
  canUpload: false,
  canMkdir: false,
  canRename: false,
  canDelete: false,
  canShowRename: false,
  canShowDelete: false,
  mutating: false,
  loading: false,
  downloadHref: "",
  multipleUpload: false,
  uploadFieldName: "files",
};

function menuItem(label: string): HTMLElement | undefined {
  return [
    ...document.body.querySelectorAll<HTMLElement>('[role="menuitem"]'),
  ].find((el) => el.textContent?.includes(label));
}

describe("FileToolbar overflow menu", () => {
  it("offers sorting and refresh from a More menu for narrow panels", async () => {
    const w = mount(FileToolbar, { attachTo: document.body, props });
    await w.get('[aria-label="More file actions"]').trigger("click");
    await flushPromises();

    menuItem("Size")!.querySelector<HTMLElement>("a,div")!.click();
    expect(w.emitted("update:sortKey")?.[0]).toEqual(["size"]);

    await w.get('[aria-label="More file actions"]').trigger("click");
    await flushPromises();
    menuItem("Descending")!.querySelector<HTMLElement>("a,div")!.click();
    expect(w.emitted("update:sortDir")?.[0]).toEqual(["desc"]);

    await w.get('[aria-label="More file actions"]').trigger("click");
    await flushPromises();
    menuItem("Refresh")!.querySelector<HTMLElement>("a,div")!.click();
    expect(w.emitted("refresh")).toHaveLength(1);
    w.unmount();
  });
});
