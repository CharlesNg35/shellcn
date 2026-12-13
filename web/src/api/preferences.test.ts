import { afterEach, describe, expect, it, vi } from "vitest";
import { setCsrfToken } from "./client";
import {
  deletePreference,
  getPreference,
  listPreferences,
  setPreference,
} from "./preferences";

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

describe("server preferences api", () => {
  afterEach(() => {
    vi.unstubAllGlobals();
    setCsrfToken("");
  });

  it("reads one key through the prefix list and treats a missing key as unset", async () => {
    const fetchMock = stubFetch({
      items: [
        { key: "dashboard.c1.main-2", value: 1, updatedAt: "" },
        {
          key: "dashboard.c1.main",
          value: { order: ["cpu"] },
          updatedAt: "2026-12-13T00:00:00Z",
        },
      ],
    });
    const pref = await getPreference<{ order: string[] }>("dashboard.c1.main");
    expect(call(fetchMock).url).toBe(
      "/api/me/preferences?prefix=dashboard.c1.main",
    );
    expect(pref?.value.order).toEqual(["cpu"]);

    stubFetch({ items: [] });
    expect(await getPreference("dashboard.c1.main")).toBeUndefined();
  });

  it("does not hide failures", async () => {
    stubFetch({ error: "boom" }, 500);
    await expect(getPreference("dashboard.c1.main")).rejects.toMatchObject({
      status: 500,
    });
  });

  it("lists by prefix", async () => {
    const fetchMock = stubFetch({ items: [] });
    await listPreferences("dashboard.c-1.");
    expect(call(fetchMock).url).toBe(
      "/api/me/preferences?prefix=dashboard.c-1.",
    );
    await listPreferences();
    expect(call(fetchMock, 1).url).toBe("/api/me/preferences");
  });

  it("writes the value wrapped, with the CSRF token, and deletes", async () => {
    setCsrfToken("csrf-1");
    const fetchMock = stubFetch({ key: "desktop.display", value: true });
    await setPreference("desktop.display", true);
    const put = call(fetchMock);
    expect(put.method).toBe("PUT");
    expect(put.url).toBe("/api/me/preferences/desktop.display");
    expect(put.body).toEqual({ value: true });
    expect(put.headers.get("X-CSRF-Token")).toBe("csrf-1");

    const delMock = stubFetch(null, 204);
    await deletePreference("desktop.display");
    expect(call(delMock).method).toBe("DELETE");
  });

  it("addresses a connection's preferences under the connection", async () => {
    const fetchMock = stubFetch({ items: [] });
    await listPreferences("dashboard.", { connectionId: "c 1" });
    expect(call(fetchMock).url).toBe(
      "/api/connections/c%201/preferences?prefix=dashboard.",
    );
    const putMock = stubFetch({ key: "dashboard.main", value: [] });
    await setPreference("dashboard.main", [], { connectionId: "c1" });
    expect(call(putMock).url).toBe(
      "/api/connections/c1/preferences/dashboard.main",
    );
  });
});
