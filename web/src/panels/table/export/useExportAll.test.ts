import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { effectScope } from "vue";
import { ApiError } from "@/api/client";
import type {
  StreamedExportSpec,
  StreamedExportStatus,
} from "@/api/dataSource";

const addToast = vi.fn();
const status = vi.fn();
const cancelExport = vi.fn(async () => {});
vi.mock("primevue/usetoast", () => ({ useToast: () => ({ add: addToast }) }));
vi.mock("@/api/dataSource", () => ({
  streamedExportStatus: (...args: unknown[]) => status(...args),
  cancelStreamedExport: (...args: unknown[]) => cancelExport(...(args as [])),
}));

const { useExportAll, EXPORT_MAX_ROWS, EXPORT_POLL_MS } =
  await import("./useExportAll");

function done(
  outcome: StreamedExportStatus["outcome"],
  rows: number,
  error?: string,
): StreamedExportStatus {
  return {
    id: "x1",
    state: "done",
    rows,
    maxRows: EXPORT_MAX_ROWS,
    outcome,
    error,
  };
}

type Start = (
  spec: StreamedExportSpec,
  onError: (m: string) => void,
) => Promise<string>;

function setup(start = vi.fn<Start>(async () => "x1")) {
  const scope = effectScope();
  const exp = scope.run(() =>
    useExportAll({
      name: () => "Users",
      columns: () => ["id", "name"],
      connectionId: () => "c1",
      start,
    }),
  )!;
  return { exp, start, scope };
}

describe("useExportAll", () => {
  beforeEach(() => {
    vi.useFakeTimers();
    addToast.mockReset();
    status.mockReset();
    cancelExport.mockClear();
  });
  afterEach(() => vi.useRealTimers());

  it("asks the server for the view's columns and follows the export to its end", async () => {
    status
      .mockResolvedValueOnce({ ...done(undefined, 0), state: "preparing" })
      .mockResolvedValueOnce({ ...done(undefined, 2500), state: "running" })
      .mockResolvedValueOnce(done("complete", 4000));
    const { exp, start } = setup();
    const run = exp.run("ndjson");
    await vi.advanceTimersByTimeAsync(0);
    expect(start.mock.calls[0][0]).toEqual({
      format: "ndjson",
      columns: ["id", "name"],
      name: "Users",
      maxRows: EXPORT_MAX_ROWS,
    });
    expect(exp.phase.value).toBe("preparing");
    await vi.advanceTimersByTimeAsync(EXPORT_POLL_MS * 2);
    expect(exp.phase.value).toBe("running");
    expect(exp.fetched.value).toBe(2500);
    await vi.advanceTimersByTimeAsync(EXPORT_POLL_MS);
    await run;
    expect(exp.running.value).toBe(false);
    expect(addToast.mock.calls[0][0]).toMatchObject({
      severity: "success",
      summary: "Exported 4,000 rows of Users (NDJSON)",
    });
  });

  it("warns when the export stopped at the row limit", async () => {
    status.mockResolvedValue(done("truncated", EXPORT_MAX_ROWS));
    const { exp } = setup();
    const run = exp.run("csv");
    await vi.advanceTimersByTimeAsync(EXPORT_POLL_MS);
    await run;
    expect(addToast.mock.calls[0][0]).toMatchObject({
      severity: "warn",
      summary: `Exported the first ${EXPORT_MAX_ROWS.toLocaleString()} rows of Users (CSV)`,
    });
  });

  it("reports a failed export with the server's reason", async () => {
    status.mockResolvedValue(
      done("failed", 3000, "access to this connection ended during the export"),
    );
    const { exp } = setup();
    const run = exp.run("csv");
    await vi.advanceTimersByTimeAsync(EXPORT_POLL_MS);
    await run;
    expect(addToast.mock.calls[0][0]).toMatchObject({
      severity: "error",
      detail: "access to this connection ended during the export",
    });
  });

  it("reports a refused start, such as too many exports at once", async () => {
    const { exp } = setup(
      vi.fn<Start>(async () => {
        throw new ApiError(429, "you already have 2 exports running");
      }),
    );
    await exp.run("csv");
    expect(addToast.mock.calls[0][0]).toMatchObject({
      severity: "error",
      detail: "you already have 2 exports running",
    });
    expect(exp.running.value).toBe(false);
  });

  it("cancels on the server and reports only the cancel", async () => {
    status.mockResolvedValue({ ...done(undefined, 10), state: "running" });
    const { exp } = setup();
    const run = exp.run("csv");
    await vi.advanceTimersByTimeAsync(EXPORT_POLL_MS);
    exp.cancel();
    await vi.advanceTimersByTimeAsync(EXPORT_POLL_MS * 3);
    await run;
    expect(cancelExport).toHaveBeenCalledWith("c1", "x1");
    expect(addToast.mock.calls.map((c) => c[0].summary)).toEqual([
      "Export cancelled",
    ]);
    expect(exp.running.value).toBe(false);
  });

  it("keeps following after its view goes away, so the outcome still lands", async () => {
    status
      .mockResolvedValueOnce({ ...done(undefined, 10), state: "running" })
      .mockResolvedValueOnce(done("truncated", EXPORT_MAX_ROWS));
    const { exp, scope } = setup();
    const run = exp.run("csv");
    await vi.advanceTimersByTimeAsync(EXPORT_POLL_MS);
    scope.stop();
    await vi.advanceTimersByTimeAsync(EXPORT_POLL_MS);
    await run;
    expect(addToast.mock.calls[0][0].severity).toBe("warn");
    expect(cancelExport).not.toHaveBeenCalled();
  });

  it("warns when the source changed under the export", async () => {
    status.mockResolvedValue({ ...done("complete", 900), changed: true });
    const { exp } = setup();
    const run = exp.run("csv");
    await vi.advanceTimersByTimeAsync(EXPORT_POLL_MS);
    await run;
    expect(addToast.mock.calls[0][0]).toMatchObject({
      severity: "warn",
      detail: expect.stringContaining("skipped or repeated"),
    });
  });
});
