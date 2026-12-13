import { afterEach, describe, expect, it, vi } from "vitest";
import { installFetch } from "../test/fetchMock";
import { SlowXHR } from "../test/slowXhr";
import {
  downloadRoute,
  UploadCancelledError,
  uploadFiles,
  type UploadProgress,
} from "./dataSource";
import type { ApiError } from "./client";

afterEach(() => {
  vi.unstubAllGlobals();
  SlowXHR.reset();
  document.body.innerHTML = "";
});

const file = () => new File(["hello"], "hello.txt");

describe("uploadFiles", () => {
  it("aborts the request when the signal fires", async () => {
    vi.stubGlobal("XMLHttpRequest", SlowXHR);
    const controller = new AbortController();
    const pending = uploadFiles("conn", "x.upload", {}, [file()], {}, "files", {
      signal: controller.signal,
      onProgress: () => {},
    });
    controller.abort();
    await expect(pending).rejects.toBeInstanceOf(UploadCancelledError);
    expect(SlowXHR.latest?.aborted).toBe(true);
  });

  it("reports a processing phase once every byte is sent", async () => {
    vi.stubGlobal("XMLHttpRequest", SlowXHR);
    const seen: UploadProgress[] = [];
    const pending = uploadFiles("conn", "x.upload", {}, [file()], {}, "files", {
      onProgress: (p) => seen.push(p),
    });
    SlowXHR.latest!.finishSending();
    expect(seen.at(-1)?.processing).toBe(true);
    SlowXHR.latest!.respond();
    await expect(pending).resolves.toEqual({ ok: true });
  });

  it("cancels a fetch upload without progress through the same signal", async () => {
    vi.stubGlobal(
      "fetch",
      vi.fn(
        (_url: string, init?: RequestInit) =>
          new Promise((_, reject) => {
            init?.signal?.addEventListener("abort", () =>
              reject(new DOMException("aborted", "AbortError")),
            );
          }),
      ),
    );
    const controller = new AbortController();
    const pending = uploadFiles("conn", "x.upload", {}, [file()], {}, "files", {
      signal: controller.signal,
    });
    controller.abort();
    await expect(pending).rejects.toBeInstanceOf(UploadCancelledError);
  });
});

describe("downloadRoute", () => {
  it("mints a ticket for the route invocation and lets the browser fetch it", async () => {
    const fetchMock = installFetch(() => ({
      status: 201,
      body: { ticket: "tk/1" },
    }));

    await downloadRoute(
      "conn",
      "x.archive",
      {},
      { root: "/srv" },
      {
        paths: ["/a", "/b"],
      },
    );

    const [url, init] = fetchMock.mock.calls[0]!;
    expect(url).toBe("/api/connections/conn/downloads");
    expect(JSON.parse(String(init?.body))).toEqual({
      routeId: "x.archive",
      params: { root: "/srv" },
      body: { paths: ["/a", "/b"] },
    });
    const frame = document.querySelector("iframe");
    expect(frame?.hidden).toBe(true);
    expect(frame?.getAttribute("src")).toBe(
      "/api/connections/conn/downloads?ticket=tk%2F1",
    );
  });

  it("surfaces an error page instead of a download", async () => {
    installFetch(() => ({ status: 201, body: { ticket: "t" } }));
    const errors: ApiError[] = [];

    await downloadRoute("conn", "x.archive", {}, {}, undefined, {
      onError: (e) => errors.push(e),
    });

    const frame = document.querySelector("iframe")!;
    Object.defineProperty(frame, "contentDocument", {
      value: {
        body: {
          textContent:
            '{"error":"too large: the selection is larger than 2048 MiB"}',
        },
      },
    });
    frame.dispatchEvent(new Event("load"));
    expect(errors[0]?.message).toContain("larger than 2048 MiB");
    expect(document.querySelector("iframe")).toBeNull();
  });

  it("does not report a started download as a failure when the frame loads empty", async () => {
    installFetch(() => ({ status: 201, body: { ticket: "t" } }));
    const errors: ApiError[] = [];

    await downloadRoute("conn", "x.archive", {}, {}, undefined, {
      onError: (e) => errors.push(e),
    });

    const frame = document.querySelector("iframe")!;
    Object.defineProperty(frame, "contentDocument", {
      value: { body: { textContent: "" } },
    });
    frame.dispatchEvent(new Event("load"));
    expect(errors).toEqual([]);
  });
});
