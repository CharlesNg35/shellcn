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
  const view = useLogView(lines, matcher, following);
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

  it("re-matches only the shifted tail when a late line is merged in", async () => {
    const s = setup(["a1", "b1", "a2", "a3"]);
    const tested: string[] = [];
    const base = buildMatcher({
      text: "a",
      regex: false,
      caseSensitive: false,
      levels: [],
    });
    s.matcher.value = {
      ...base,
      test: (line) => {
        tested.push(line.text);
        return base.test(line);
      },
    };
    await nextTick();
    const [a1, b1, a2, a3] = s.lines.value;
    tested.length = 0;
    // As the buffer does: the late line goes in after a1 and the lines after
    // it keep their objects and ids but take new, higher order numbers.
    const late = parseLogLine(50, "a0 late");
    late.seq = 100;
    b1.seq = 101;
    a2.seq = 102;
    a3.seq = 103;
    s.lines.value = [a1, late, b1, a2, a3];
    await nextTick();
    expect(s.view.visible.value.map((l) => l.text)).toEqual([
      "a1",
      "a0 late",
      "a2",
      "a3",
    ]);
    expect(s.view.visible.value[2]).toBe(a2);
    expect(tested).toEqual(["a0 late", "b1", "a2", "a3"]);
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
