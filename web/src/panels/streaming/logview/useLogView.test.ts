import { describe, expect, it } from "vitest";
import { nextTick, ref, shallowRef } from "vue";
import { useLogView } from "./useLogView";
import { buildMatcher } from "./logMatcher";
import { parseLogLine, type LogLine } from "./logLine";

function setup(initial: string[] = []) {
  let seq = 0;
  const lines = shallowRef<LogLine[]>(
    initial.map((t) => parseLogLine(seq++, t)),
  );
  const matcher = shallowRef(
    buildMatcher({ text: "", regex: false, caseSensitive: false, levels: [] }),
  );
  const following = ref(true);
  const received = ref(initial.length);
  const view = useLogView(lines, matcher, following, received);
  return {
    lines,
    matcher,
    following,
    view,
    push(...texts: string[]) {
      lines.value = [
        ...lines.value,
        ...texts.map((t) => parseLogLine(seq++, t)),
      ];
      received.value += texts.length;
    },
    // What the buffer does when a late line is merged: the tail gets new ids.
    reissue(from: number) {
      lines.value = lines.value.map((l, i) =>
        i < from ? l : { ...l, id: seq++ },
      );
    },
    roll(keep: number) {
      lines.value = lines.value.slice(-keep);
    },
    filter(text: string) {
      matcher.value = buildMatcher({
        text,
        regex: false,
        caseSensitive: false,
        levels: [],
      });
    },
  };
}

describe("useLogView", () => {
  it("only tests lines added since the last update", async () => {
    const s = setup(["a1", "b1"]);
    let calls = 0;
    const base = buildMatcher({
      text: "a",
      regex: false,
      caseSensitive: false,
      levels: [],
    });
    s.matcher.value = {
      ...base,
      test: (line) => {
        calls += 1;
        return base.test(line);
      },
    };
    await nextTick();
    expect(s.view.visible.value.map((l) => l.text)).toEqual(["a1"]);
    calls = 0;
    s.push("a2", "b2");
    await nextTick();
    expect(calls).toBe(2);
    expect(s.view.visible.value.map((l) => l.text)).toEqual(["a1", "a2"]);
  });

  it("rebuilds a filtered view when the buffer re-issues its tail", async () => {
    const s = setup(["a1", "b1", "a2"]);
    s.filter("a");
    await nextTick();
    const [a1, b1, a2] = s.lines.value;
    let seq = 100;
    const reissue = (line: LogLine) => ({ ...line, id: seq++ });
    s.lines.value = [
      reissue(a1),
      reissue(parseLogLine(0, "a0 late")),
      reissue(b1),
      reissue(a2),
    ];
    await nextTick();
    expect(s.view.visible.value.map((l) => l.text)).toEqual([
      "a1",
      "a0 late",
      "a2",
    ]);
  });

  it("drops filtered lines that rolled out of the buffer", async () => {
    const s = setup(["a1", "b1", "a2"]);
    s.filter("a");
    await nextTick();
    s.push("a3");
    s.roll(2);
    await nextTick();
    expect(s.view.visible.value.map((l) => l.text)).toEqual(["a2", "a3"]);
  });

  it("freezes the rows while paused and counts lines that arrived since", async () => {
    const s = setup(["l1", "l2"]);
    s.following.value = false;
    await nextTick();
    s.push("l3", "l4", "l5");
    s.roll(3);
    await nextTick();
    expect(s.view.visible.value.map((l) => l.text)).toEqual(["l1", "l2"]);
    expect(s.view.newLines.value).toBe(3);

    s.following.value = true;
    await nextTick();
    expect(s.view.visible.value.map((l) => l.text)).toEqual(["l3", "l4", "l5"]);
    expect(s.view.newLines.value).toBe(0);
  });

  it("does not count a re-issued tail as new lines while paused", async () => {
    const s = setup(["l1", "l2", "l3"]);
    s.following.value = false;
    await nextTick();
    s.push("l4");
    for (let i = 0; i < 5; i += 1) s.reissue(0);
    await nextTick();
    expect(s.view.newLines.value).toBe(1);
  });

  it("applies a filter change to the frozen rows", async () => {
    const s = setup(["a1", "b1"]);
    s.following.value = false;
    await nextTick();
    s.filter("b");
    await nextTick();
    expect(s.view.visible.value.map((l) => l.text)).toEqual(["b1"]);
  });

  it("empties a paused view when the buffer is cleared", async () => {
    const s = setup(["a1"]);
    s.following.value = false;
    await nextTick();
    s.lines.value = [];
    await nextTick();
    expect(s.view.visible.value).toEqual([]);
  });
});
