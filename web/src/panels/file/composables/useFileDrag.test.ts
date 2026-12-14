import { afterEach, describe, expect, it, vi } from "vitest";
import type { FileEntry } from "@/types/projection";
import { FILE_DRAG_TYPE, dragsToDesktop, useFileDrag } from "./useFileDrag";

function transfer() {
  const data = new Map<string, string>();
  return {
    data,
    types: [] as string[],
    effectAllowed: "",
    dropEffect: "",
    setData(type: string, value: string) {
      data.set(type, value);
      this.types.push(type);
    },
    getData: (type: string) => data.get(type) ?? "",
  };
}

const file: FileEntry = {
  name: "a.txt",
  path: "/w/a.txt",
  isDir: false,
  mime: "text/plain",
};
const dir: FileEntry = { name: "box", path: "/w/box", isDir: true };

function drag(selected = new Set<string>(), scope = "s1") {
  const moveInto = vi.fn();
  const d = useFileDrag({
    scope: () => scope,
    selectedPaths: () => selected,
    downloadUrl: () => "/api/dl?p=a",
    canMove: () => true,
    moveInto,
  });
  return { d, moveInto };
}

describe("useFileDrag", () => {
  afterEach(() => vi.unstubAllGlobals());

  function chromium(yes: boolean): void {
    vi.stubGlobal(
      "navigator",
      yes
        ? { userAgentData: { brands: [] }, userAgent: "" }
        : {
            userAgent:
              "Mozilla/5.0 (X11; Linux x86_64; rv:133.0) Gecko/20100101 Firefox/133.0",
          },
    );
  }

  it("offers a desktop download and the selection it belongs to", () => {
    chromium(true);
    const { d } = drag(new Set(["/w/a.txt", "/w/b.txt"]));
    const dt = transfer();
    d.start({ dataTransfer: dt } as unknown as DragEvent, file);
    expect(dt.data.get("DownloadURL")).toMatch(
      /^text\/plain:a\.txt:http:\/\/.+\/api\/dl\?p=a$/,
    );
    expect(JSON.parse(dt.data.get(FILE_DRAG_TYPE)!).paths).toEqual([
      "/w/a.txt",
      "/w/b.txt",
    ]);
  });

  it("moves into a folder row from the same scope only, never into itself", () => {
    const { d, moveInto } = drag();
    const dt = transfer();
    dt.setData(
      FILE_DRAG_TYPE,
      JSON.stringify({ scope: "s1", paths: ["/w/a.txt", "/w/box"] }),
    );
    const ev = {
      dataTransfer: dt,
      preventDefault: vi.fn(),
      stopPropagation: vi.fn(),
    } as unknown as DragEvent;
    d.enter(ev, dir);
    expect(d.over.value).toBe("/w/box");
    d.drop(ev, dir);
    expect(moveInto).toHaveBeenCalledWith(["/w/a.txt"], dir);

    const other = drag(new Set(), "s2");
    other.d.drop(ev, dir);
    expect(other.moveInto).not.toHaveBeenCalled();
  });

  it("does not offer a read-only row as draggable where the desktop drop does nothing", () => {
    const readOnly = (desktop: boolean) => {
      chromium(desktop);
      return useFileDrag({
        scope: () => "s1",
        selectedPaths: () => new Set(),
        downloadUrl: () => "/api/dl?p=a",
        canMove: () => false,
        moveInto: vi.fn(),
      });
    };
    expect(readOnly(true).draggable(file)).toBe(true);
    expect(readOnly(false).draggable(file)).toBe(false);

    const dt = transfer();
    drag().d.start({ dataTransfer: dt } as unknown as DragEvent, file);
    expect(dt.data.has("DownloadURL")).toBe(false);
    expect(dt.data.has(FILE_DRAG_TYPE)).toBe(true);
  });

  it("detects Chrome on plain HTTP, where userAgentData is missing", () => {
    vi.stubGlobal("navigator", {
      userAgent:
        "Mozilla/5.0 (X11; Linux x86_64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36",
    });
    expect(dragsToDesktop()).toBe(true);
    const dt = transfer();
    drag().d.start({ dataTransfer: dt } as unknown as DragEvent, file);
    expect(dt.data.has("DownloadURL")).toBe(true);

    vi.stubGlobal("navigator", {
      userAgent:
        "Mozilla/5.0 (Macintosh; Intel Mac OS X 14_7) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/18.1 Safari/605.1.15",
    });
    expect(dragsToDesktop()).toBe(false);
  });
});
