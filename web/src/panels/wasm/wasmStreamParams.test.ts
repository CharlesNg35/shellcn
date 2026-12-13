import { mount, flushPromises } from "@vue/test-utils";
import { nextTick } from "vue";
import { afterEach, expect, it, vi } from "vitest";
import { installFetch } from "@/test/fetchMock";
import WasmPanel from "./WasmPanel.vue";
import WasmStage from "./WasmStage.vue";
import { disposeWasmStage } from "./wasmStage";

afterEach(() => {
  disposeWasmStage();
  vi.unstubAllGlobals();
  document.body.innerHTML = "";
});

it("keeps the manifest-declared stream params when the iframe asks for others", async () => {
  const tickets: unknown[] = [];
  installFetch((_url, init) => {
    if (init?.body) tickets.push(JSON.parse(String(init.body)));
    return { body: { ticket: "t" } };
  });
  vi.stubGlobal(
    "WebSocket",
    class extends EventTarget {
      close() {}
      send() {}
    },
  );
  mount(WasmStage);
  mount(WasmPanel, {
    attachTo: document.body,
    props: {
      connectionId: "c1",
      panelKey: "c1:wasm",
      config: {
        entry: "app.wasm",
        assets: [{ path: "app.wasm", source: { routeId: "wasm.asset" } }],
        bridge: {
          streams: [{ routeId: "vm.console", params: { vmid: "101" } }],
        },
      },
    },
  });
  await flushPromises();
  await nextTick();
  const iframe = document.body.querySelector("iframe")!;
  window.dispatchEvent(
    new MessageEvent("message", {
      source: iframe.contentWindow,
      data: {
        source: "shellcn.wasm",
        type: "stream.open",
        id: "s1",
        routeId: "vm.console",
        params: { vmid: "999", extra: "x" },
      },
    }),
  );
  await flushPromises();
  expect(JSON.stringify(tickets)).toContain('"vmid":"101"');
  expect(JSON.stringify(tickets)).not.toContain('"vmid":"999"');
});
