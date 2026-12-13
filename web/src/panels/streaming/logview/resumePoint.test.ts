import { describe, expect, it } from "vitest";
import { parseLogLine, splitFrame, systemLine } from "./logLine";
import { resumePoint, timeKey } from "./resumePoint";

function parse(text: string) {
  return splitFrame(text).map((raw, i) => parseLogLine(i, raw));
}

function kept(shown: string, replay: string): string[] {
  const point = resumePoint(parse(shown))!;
  return parse(replay)
    .filter(point.accept)
    .map((l) => (l.source ? `[${l.source}] ${l.text}` : l.text));
}

describe("resumePoint", () => {
  it("drops the line docker replays at an inclusive since and keeps what follows", () => {
    const shown =
      "2026-12-12T10:00:00.100000000Z a\n2026-12-12T10:00:00.200000000Z b\n";
    expect(resumePoint(parse(shown))?.since).toBe(
      "2026-12-12T10:00:00.200000000Z",
    );
    expect(
      kept(
        shown,
        "2026-12-12T10:00:00.200000000Z b\n2026-12-12T10:00:00.300000000Z c\n",
      ),
    ).toEqual(["c"]);
  });

  it("drops a whole replayed second from a second-precision resume but keeps lines new in it", () => {
    const shown =
      "2026-12-12T10:00:00Z start\n2026-12-12T10:00:01Z x\n2026-12-12T10:00:01Z y\n";
    expect(
      kept(
        shown,
        "2026-12-12T10:00:01Z x\n2026-12-12T10:00:01Z y\n2026-12-12T10:00:01Z z\n2026-12-12T10:00:02Z w\n",
      ),
    ).toEqual(["z", "w"]);
  });

  it("keeps a repeated identical line that is genuinely new", () => {
    const shown = "2026-12-12T10:00:01Z tick\n";
    expect(
      kept(shown, "2026-12-12T10:00:01Z tick\n2026-12-12T10:00:01Z tick\n"),
    ).toEqual(["tick"]);
  });

  it("an exited container replays only lines already shown", () => {
    const shown =
      "2026-12-12T10:00:00.1Z boot\n2026-12-12T10:00:00.5Z exiting\n";
    expect(kept(shown, "2026-12-12T10:00:00.5Z exiting\n")).toEqual([]);
  });

  it("resumes every source from the oldest of their last lines", () => {
    const shown = [
      "[pod/a] 2026-12-12T10:00:05Z a5",
      "[pod/b] 2026-12-12T10:00:02Z b2",
      "[pod/a] 2026-12-12T10:00:06Z a6",
      "",
    ].join("\n");
    expect(resumePoint(parse(shown))?.since).toBe("2026-12-12T10:00:02Z");
    expect(
      kept(
        shown,
        [
          "[pod/b] 2026-12-12T10:00:02Z b2",
          "[pod/a] 2026-12-12T10:00:05Z a5",
          "[pod/a] 2026-12-12T10:00:06Z a6",
          "[pod/b] 2026-12-12T10:00:03Z b3",
          "[pod/a] 2026-12-12T10:00:07Z a7",
          "",
        ].join("\n"),
      ),
    ).toEqual(["[pod/b] b3", "[pod/a] a7"]);
  });

  it("keeps a cursor for a source that has been quiet for most of the buffer", () => {
    const shown = [
      "[pod/quiet] 2026-12-12T10:00:00Z q1",
      ...Array.from(
        { length: 9000 },
        (_, i) =>
          `[pod/busy] 2026-12-12T10:00:${String(1 + Math.floor(i / 200)).padStart(2, "0")}Z b${i}`,
      ),
      "",
    ].join("\n");
    expect(
      kept(
        shown,
        "[pod/quiet] 2026-12-12T10:00:00Z q1\n[pod/quiet] 2026-12-12T10:00:50Z q2\n",
      ),
    ).toEqual(["[pod/quiet] q2"]);
  });

  it("ignores viewer notices and lines without a timestamp", () => {
    expect(resumePoint([systemLine(0, "stream resumed")])).toBeNull();
    expect(resumePoint(parse("no time\n"))).toBeNull();
  });

  it("orders fractional and offset timestamps by instant", () => {
    expect(timeKey("2026-12-12T10:00:00.5Z", 0)).toBe(
      "2026-12-12T10:00:00.500000000",
    );
    expect(
      timeKey("2026-12-12T12:00:00+02:00", Date.parse("2026-12-12T10:00:00Z")),
    ).toBe("2026-12-12T10:00:00.000000000");
  });
});
