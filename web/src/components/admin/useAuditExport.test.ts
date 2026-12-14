import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { installFetch } from "../../test/fetchMock";

const toast = { add: vi.fn() };
vi.mock("primevue/usetoast", () => ({ useToast: () => toast }));
const saved: { name: string }[] = [];
vi.mock("@/panels/file/transfers/download", () => ({
  saveBlob: (_blob: Blob, name: string) => saved.push({ name }),
}));

import { auditExportUrl, fileNameFrom, useAuditExport } from "./useAuditExport";

describe("useAuditExport", () => {
  beforeEach(() => {
    toast.add.mockReset();
    saved.length = 0;
  });
  afterEach(() => vi.unstubAllGlobals());

  it("asks for every row matching the applied filters in the chosen format", () => {
    expect(
      auditExportUrl("/audit/me/export", "ndjson", {
        event: " login ",
        result: "denied",
        risk: "",
      }),
    ).toBe("/api/audit/me/export?format=ndjson&event=login&result=denied");
  });

  it("saves the file under the name the server gave it and says so", async () => {
    const fetch = installFetch(() => ({
      body: "time,event\n",
      headers: {
        "Content-Disposition":
          'attachment; filename="audit-alice-2026-12-14T10-00-00.csv"',
      },
    }));
    const exporter = useAuditExport(() => "/audit/me/export");
    await exporter.run("csv", { result: "allowed" });
    expect(fetch.mock.calls[0][0]).toBe(
      "/api/audit/me/export?format=csv&result=allowed",
    );
    expect(saved).toEqual([{ name: "audit-alice-2026-12-14T10-00-00.csv" }]);
    expect(toast.add).toHaveBeenCalledTimes(1);
    expect(toast.add).toHaveBeenCalledWith(
      expect.objectContaining({ severity: "success" }),
    );
    expect(exporter.running.value).toBe(false);
  });

  it("runs one export at a time, so a double click saves and toasts once", async () => {
    const fetch = installFetch(() => ({ body: "time\n" }));
    const exporter = useAuditExport(() => "/audit/me/export");
    await Promise.all([exporter.run("csv", {}), exporter.run("csv", {})]);
    expect(fetch).toHaveBeenCalledTimes(1);
    expect(saved).toHaveLength(1);
    expect(toast.add).toHaveBeenCalledTimes(1);
  });

  it("warns when the server cut the export at its row cap, and refreshes once done", async () => {
    installFetch(() => ({
      body: "time\n",
      headers: {
        "Content-Disposition":
          'attachment; filename="audit-alice-truncated-2026-12-14T10-00-00.csv"',
        "X-Export-Truncated": "100000",
      },
    }));
    const done = vi.fn();
    await useAuditExport(() => "/audit/me/export", done).run("csv", {});
    expect(toast.add).toHaveBeenCalledTimes(1);
    expect(toast.add).toHaveBeenCalledWith(
      expect.objectContaining({
        severity: "warn",
        summary: `Exported the first ${(100000).toLocaleString()} rows`,
        detail: expect.stringContaining("Narrow the filters for the rest."),
      }),
    );
    expect(done).toHaveBeenCalledTimes(1);
  });

  it("does not refresh after a refused export", async () => {
    installFetch(() => ({ status: 429, body: { error: "busy" } }));
    const done = vi.fn();
    await useAuditExport(() => "/audit/me/export", done).run("csv", {});
    expect(done).not.toHaveBeenCalled();
  });

  it("says why an export was refused, once", async () => {
    installFetch(() => ({
      status: 429,
      body: { error: "you already have 2 exports running" },
    }));
    await useAuditExport(() => "/audit/me/export").run("csv", {});
    expect(saved).toEqual([]);
    expect(toast.add).toHaveBeenCalledTimes(1);
    expect(toast.add).toHaveBeenCalledWith(
      expect.objectContaining({
        severity: "error",
        detail: "you already have 2 exports running",
      }),
    );
  });

  it("falls back to a plain name without a disposition", () => {
    expect(fileNameFrom(null, "audit.csv")).toBe("audit.csv");
  });
});
