import { systemLine, type LogLine } from "./logLine";
import type { ResumePoint } from "./resumePoint";

export interface Admitted {
  lines: LogLine[];
  // True when a line the source logged arrived that the viewer did not have.
  progressed: boolean;
}

// Decides which parsed lines of a frame the viewer keeps and whether they are
// news. A resumed stream replays what the viewer already shows, so behind a
// resume point only timestamped lines prove the source moved on. Server
// notices ("No pods found") repeat on every open; each is shown once until the
// view is cleared, and never counts as progress.
export function createFrameIntake() {
  let boundary: ResumePoint | null = null;
  let announce = false;
  const notices = new Set<string>();

  // `announceGap` marks the gap with a notice before the first new line,
  // which only means something when lines are already shown.
  function resumeFrom(point: ResumePoint | null, announceGap: boolean): void {
    boundary = point;
    announce = announceGap;
  }

  // Every open of a resumed stream replays relative to what is shown now, so
  // the boundary is rebuilt rather than reused half spent.
  function reopened(point: () => ResumePoint | null): void {
    if (boundary) boundary = point();
  }

  function reset(): void {
    boundary = null;
    announce = false;
    notices.clear();
  }

  function admit(parsed: LogLine[]): Admitted {
    const lines: LogLine[] = [];
    let progressed = false;
    for (const line of parsed) {
      if (line.notice) {
        if (notices.has(line.text)) continue;
        notices.add(line.text);
        lines.push(line);
        continue;
      }
      if (boundary && !boundary.accept(line)) continue;
      if (announce) {
        announce = false;
        lines.push(systemLine(0, "stream resumed"));
      }
      lines.push(line);
      if (!boundary || line.ts !== undefined) progressed = true;
    }
    return { lines, progressed };
  }

  return { resumeFrom, reopened, reset, admit };
}
