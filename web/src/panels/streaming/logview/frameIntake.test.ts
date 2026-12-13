import { describe, expect, it } from "vitest";
import { createFrameIntake } from "./frameIntake";
import { parseLogLine, splitFrame } from "./logLine";
import { resumePoint } from "./resumePoint";

const parse = (frame: string) =>
  splitFrame(frame).map((raw, i) => parseLogLine(i, raw));
const texts = (lines: { text: string }[]) => lines.map((l) => l.text);

describe("frame intake", () => {
  it("counts every line of a fresh stream, but never a server notice", () => {
    const intake = createFrameIntake();
    expect(
      intake.admit(parse("\u001eNo pods found for deployment/web.\n")),
    ).toMatchObject({ progressed: false });
    expect(intake.admit(parse("plain line\n"))).toMatchObject({
      progressed: true,
    });
  });

  it("behind a resume point only a new timestamped line is progress", () => {
    const shown = parse("[p/c] 2026-12-12T10:00:05Z done\n");
    const intake = createFrameIntake();
    intake.resumeFrom(resumePoint(shown), true);

    const replay = intake.admit(
      parse("Showing 10 pods of jobs/batch\n[p/c] 2026-12-12T10:00:05Z done\n"),
    );
    expect(replay.progressed).toBe(false);
    expect(texts(replay.lines)).toEqual([
      "stream resumed",
      "Showing 10 pods of jobs/batch",
    ]);

    const fresh = intake.admit(parse("[p/c] 2026-12-12T10:00:06Z next\n"));
    expect(fresh.progressed).toBe(true);
    expect(texts(fresh.lines)).toEqual(["next"]);
  });

  it("shows a repeated notice once until reset", () => {
    const intake = createFrameIntake();
    const notice = "\u001eShowing 10 pods of jobs/batch — more matched\n";
    expect(intake.admit(parse(notice)).lines).toHaveLength(1);
    expect(intake.admit(parse(`${notice}line\n`)).lines).toHaveLength(1);
    intake.reset();
    expect(intake.admit(parse(notice)).lines).toHaveLength(1);
  });

  it("rebuilds the boundary on every reopen so a second replay is dropped too", () => {
    const shown = parse("2026-12-12T10:00:05Z done\n");
    const intake = createFrameIntake();
    intake.resumeFrom(resumePoint(shown), false);
    expect(intake.admit(parse("2026-12-12T10:00:05Z done\n")).lines).toEqual(
      [],
    );
    intake.reopened(() => resumePoint(shown));
    expect(intake.admit(parse("2026-12-12T10:00:05Z done\n")).lines).toEqual(
      [],
    );
  });
});
