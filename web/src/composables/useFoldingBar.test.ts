import { describe, expect, it } from "vitest";
import { nextTick, ref } from "vue";
import { foldingState } from "./useFoldingBar";

describe("foldingState", () => {
  it("folds once the title would be squeezed and stays folded without oscillating", async () => {
    const title = ref(400);
    const bar = ref(300);
    const s = foldingState(title, bar, 240);
    await nextTick();
    expect(s.folded.value).toBe(false);

    title.value = 200;
    await nextTick();
    expect(s.folded.value).toBe(true);

    // folding frees 220px, so the title grows; the remembered full width keeps it folded
    bar.value = 80;
    title.value = 420;
    await nextTick();
    expect(s.folded.value).toBe(true);

    title.value = 600;
    await nextTick();
    expect(s.folded.value).toBe(false);
  });

  it("remeasures when the bar's content changes", async () => {
    const title = ref(200);
    const bar = ref(300);
    const s = foldingState(title, bar, 240);
    await nextTick();
    expect(s.folded.value).toBe(true);
    s.remeasure();
    expect(s.folded.value).toBe(false);
  });

  it("keeps folding live when the content changes while unfolded", async () => {
    const title = ref(400);
    const bar = ref(300);
    const s = foldingState(title, bar, 240);
    await nextTick();
    s.remeasure();
    await nextTick();
    // same bar width, so no resize fires; the title shrinking must still fold
    title.value = 200;
    await nextTick();
    expect(s.folded.value).toBe(true);
  });
});
