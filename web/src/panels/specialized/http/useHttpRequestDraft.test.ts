import { describe, expect, it } from "vitest";
import { nextTick, ref } from "vue";
import type { HTTPClientConfig } from "@/types/projection";
import { useHttpRequestDraft } from "./useHttpRequestDraft";
import { newRow } from "./httpRequestModel";

describe("useHttpRequestDraft", () => {
  it("seeds the draft from config defaults", () => {
    const draft = useHttpRequestDraft(() => ({
      methods: ["GET", "POST"],
      defaultMethod: "post",
      defaultUrl: "/items?limit=10",
      defaultHeaders: [{ key: "Accept", value: "text/plain" }],
      defaultBody: "{}",
    }));
    expect(draft.method.value).toBe("POST");
    expect(draft.url.value).toBe("/items?limit=10");
    expect(draft.params.value.map((p) => [p.key, p.value])).toEqual([
      ["limit", "10"],
    ]);
    expect(draft.headers.value.map((h) => h.key)).toEqual(["Accept"]);
    expect(draft.body.value).toBe("{}");
  });

  it("falls back to the first declared method", () => {
    const draft = useHttpRequestDraft(() => ({
      methods: ["PUT"],
      defaultMethod: "GET",
    }));
    expect(draft.method.value).toBe("PUT");
  });

  it("re-applies defaults when the config changes", async () => {
    const config = ref<HTTPClientConfig>({ defaultUrl: "/a" });
    const draft = useHttpRequestDraft(() => config.value);
    expect(draft.url.value).toBe("/a");
    config.value = { defaultUrl: "/b?x=1", defaultMethod: "DELETE" };
    await nextTick();
    expect(draft.url.value).toBe("/b?x=1");
    expect(draft.method.value).toBe("DELETE");
    expect(draft.params.value[0].key).toBe("x");
  });

  it("syncs URL and params both ways", () => {
    const draft = useHttpRequestDraft(() => ({ defaultUrl: "/s" }));
    draft.setUrl("/s?q=one");
    expect(draft.params.value.map((p) => p.value)).toEqual(["one"]);
    draft.setParams([...draft.params.value, newRow("page", "2")]);
    expect(draft.url.value).toBe("/s?q=one&page=2");
    draft.setParams(
      draft.params.value.map((p) =>
        p.key === "q" ? { ...p, enabled: false } : p,
      ),
    );
    expect(draft.url.value).toBe("/s?page=2");
    expect(draft.params.value).toHaveLength(2);
  });
});
