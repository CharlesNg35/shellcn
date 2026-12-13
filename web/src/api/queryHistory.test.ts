import { afterEach, describe, expect, it, vi } from "vitest";
import { setCsrfToken } from "./client";
import {
  clearHistory,
  createSaved,
  deleteHistory,
  deleteSaved,
  listHistory,
  listSaved,
  recordHistory,
  updateSaved,
} from "./queryHistory";

function stubFetch(body: unknown, status = 200) {
  const fetchMock = vi.fn<
    (input: RequestInfo | URL, init?: RequestInit) => Promise<Response>
  >(async () =>
    status === 204
      ? new Response(null, { status })
      : new Response(JSON.stringify(body), {
          status,
          headers: { "Content-Type": "application/json" },
        }),
  );
  vi.stubGlobal("fetch", fetchMock);
  return fetchMock;
}

function call(fetchMock: ReturnType<typeof stubFetch>, index = 0) {
  const [input, init] = fetchMock.mock.calls[index];
  return {
    url: String(input),
    method: init?.method,
    body: init?.body ? JSON.parse(String(init.body)) : undefined,
    headers: new Headers(init?.headers),
  };
}

describe("query history api", () => {
  afterEach(() => {
    vi.unstubAllGlobals();
    setCsrfToken("");
  });

  it("lists history with only the filters that are set", async () => {
    const fetchMock = stubFetch({ items: [], hasMore: false });
    await listHistory("c 1", { scope: "db:app", q: "  users ", limit: 20 });
    expect(call(fetchMock).url).toBe(
      "/api/connections/c%201/query-history?scope=db%3Aapp&q=users&limit=20",
    );

    await listHistory("c1");
    expect(call(fetchMock, 1).url).toBe("/api/connections/c1/query-history");
  });

  it("records a run with the CSRF token", async () => {
    setCsrfToken("csrf-1");
    const fetchMock = stubFetch({ id: "h1" }, 201);
    const item = await recordHistory("c1", {
      scope: "db:app",
      query: "SELECT 1",
      status: "ok",
      elapsedMs: 4,
      rowCount: 1,
      statements: 1,
    });
    const req = call(fetchMock);
    expect(item.id).toBe("h1");
    expect(req.method).toBe("POST");
    expect(req.headers.get("X-CSRF-Token")).toBe("csrf-1");
    expect(req.body).toMatchObject({ query: "SELECT 1", status: "ok" });
  });

  it("deletes one entry or clears the connection", async () => {
    const fetchMock = stubFetch(null, 204);
    await deleteHistory("c1", "h/1");
    await clearHistory("c1");
    expect(call(fetchMock).url).toBe("/api/connections/c1/query-history/h%2F1");
    expect(call(fetchMock).method).toBe("DELETE");
    expect(call(fetchMock, 1).url).toBe("/api/connections/c1/query-history");
  });

  it("manages saved queries", async () => {
    const fetchMock = stubFetch([]);
    await listSaved("c1", "orders");
    expect(call(fetchMock).url).toBe(
      "/api/connections/c1/saved-queries?q=orders",
    );

    stubFetch({ id: "s1" }, 201);
    const created = await createSaved("c1", {
      name: "Orders",
      scope: "",
      query: "SELECT * FROM orders",
    });
    expect(created.id).toBe("s1");

    const put = stubFetch({ id: "s1" });
    await updateSaved("c1", "s1", { name: "O", scope: "", query: "SELECT 2" });
    expect(call(put).method).toBe("PUT");
    expect(call(put).url).toBe("/api/connections/c1/saved-queries/s1");

    const del = stubFetch(null, 204);
    await deleteSaved("c1", "s1");
    expect(call(del).method).toBe("DELETE");
  });
});
