import { describe, expect, it, vi } from "vitest";
import { flushPromises, mount } from "@vue/test-utils";
import { installFetch } from "@/test/fetchMock";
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

describe("FilePropertiesDialog details", () => {
  it("loads the backend's protocol facts and offers a retry when they fail", async () => {
    let fail = true;
    const fetchSpy = installFetch(() =>
      fail
        ? { status: 503, body: { error: "server busy" } }
        : {
            body: {
              sections: [
                {
                  title: "Storage",
                  rows: [
                    { label: "Storage class", value: "GLACIER_IR" },
                    { label: "ETag", value: "abc123", mono: true },
                    {
                      label: "Restored",
                      value: "2026-01-02T03:04:05Z",
                      time: true,
                    },
                  ],
                },
              ],
            },
          },
    );
    const w = mount(FilePropertiesDialog, {
      props: {
        entry,
        canChmod: false,
        canChown: false,
        visible: true,
        detailsUrl: "/api/x/details?p.path=%2Fsrv%2Frun.sh",
      },
      attachTo: document.body,
    });
    await flushPromises();
    expect(document.body.textContent).toContain("Details are unavailable");

    fail = false;
    const retry = [...document.body.querySelectorAll("button")].find((b) =>
      b.textContent?.includes("Retry"),
    )!;
    retry.click();
    await flushPromises();
    const details = body('[data-test="file-details"]');
    expect(details.textContent).toContain("Storage");
    expect(details.textContent).toContain("GLACIER_IR");
    expect(details.querySelector(".font-mono")?.textContent?.trim()).toBe(
      "abc123",
    );
    const time = details.querySelector("time")!;
    expect(time.getAttribute("datetime")).toBe("2026-01-02T03:04:05Z");
    expect(time.textContent).not.toContain("T03:04:05Z");
    expect(fetchSpy).toHaveBeenCalledTimes(2);
    w.unmount();
    vi.unstubAllGlobals();
  });

  it("asks nothing when the backend reports no details", async () => {
    const fetchSpy = installFetch(() => ({ body: {} }));
    const w = mountDialog();
    await flushPromises();
    expect(body('[data-test="file-details"]')).toBeNull();
    expect(fetchSpy).not.toHaveBeenCalled();
    w.unmount();
    vi.unstubAllGlobals();
  });
});
