import { describe, expect, it } from "vitest";
import { ref } from "vue";
import { TransferState, type Transfer } from "./types";
import { useTransferRate } from "./useTransferRate";

function running(loaded: number, size: number): Transfer {
  return {
    id: "t",
    kind: "upload",
    connectionId: "c",
    batch: 1,
    name: "a",
    dir: "/",
    size,
    loaded,
    state: TransferState.Running,
  };
}

describe("useTransferRate", () => {
  it("reports overall progress, speed and time left from sampled bytes", () => {
    const items = ref([running(0, 10 << 20)]);
    const r = useTransferRate(items);
    r.sample(0);
    items.value = [running(1 << 20, 10 << 20)];
    r.sample(1000);
    expect(r.percent.value).toBe(10);
    expect(r.speed.value).toBe("1.0 MiB/s");
    expect(r.eta.value).toBe("9s left");
  });

  it("goes quiet when nothing is moving", () => {
    const items = ref<Transfer[]>([]);
    const r = useTransferRate(items);
    r.sample(0);
    expect(r.speed.value).toBe("");
    expect(r.eta.value).toBe("");
  });
});
