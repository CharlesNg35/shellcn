export const FLOW_HIGH_WATERMARK = 512 * 1024;
export const FLOW_LOW_WATERMARK = 64 * 1024;
export const PENDING_OUTPUT_LIMIT = 2 * 1024 * 1024;

export type FlowSignal = "pause" | "resume";

export interface WriteTarget {
  write(data: string, callback?: () => void): void;
}

// TerminalOutput feeds stream frames to xterm with watermark flow control: once
// more than the high watermark is queued but not yet parsed, it asks the server
// to pause the upstream, and resumes when xterm has caught up. Frames that arrive
// before the terminal exists are held up to a byte cap (oldest dropped) without
// pausing: if the terminal never loads, nothing would ever resume the upstream.
export class TerminalOutput {
  private target: WriteTarget | null = null;
  private pending: string[] = [];
  private pendingBytes = 0;
  private inflight = 0;
  private paused = false;
  private disposed = false;
  private epoch = 0;
  private readonly signal: (s: FlowSignal) => boolean;

  constructor(signal: (s: FlowSignal) => boolean) {
    this.signal = signal;
  }

  get isPaused(): boolean {
    return this.paused;
  }

  get backlog(): number {
    return this.inflight + this.pendingBytes;
  }

  write(data: string): void {
    if (this.disposed || !data) return;
    if (!this.target) {
      this.hold(data);
      return;
    }
    this.send(this.target, data);
  }

  attach(target: WriteTarget): void {
    if (this.disposed) return;
    this.target = target;
    const held = this.pending;
    this.pending = [];
    this.pendingBytes = 0;
    for (const data of held) this.send(target, data);
    this.checkLow();
  }

  // A new upstream session starts unpaused, so any in-flight accounting from the
  // previous one is void.
  reset(): void {
    this.epoch += 1;
    this.inflight = 0;
    this.paused = false;
  }

  dispose(): void {
    if (this.disposed) return;
    this.disposed = true;
    this.target = null;
    this.pending = [];
    this.pendingBytes = 0;
    this.inflight = 0;
    if (this.paused) {
      this.paused = false;
      this.signal("resume");
    }
  }

  private hold(data: string): void {
    this.pending.push(data);
    this.pendingBytes += data.length;
    while (
      this.pendingBytes > PENDING_OUTPUT_LIMIT &&
      this.pending.length > 1
    ) {
      this.pendingBytes -= this.pending.shift()!.length;
    }
  }

  private send(target: WriteTarget, data: string): void {
    const epoch = this.epoch;
    this.inflight += data.length;
    target.write(data, () => {
      if (epoch !== this.epoch || this.disposed) return;
      this.inflight = Math.max(0, this.inflight - data.length);
      this.checkLow();
    });
    this.checkHigh();
  }

  private checkHigh(): void {
    if (!this.paused && this.backlog > FLOW_HIGH_WATERMARK) {
      this.paused = this.signal("pause");
    }
  }

  private checkLow(): void {
    if (this.paused && this.backlog < FLOW_LOW_WATERMARK) {
      this.paused = false;
      this.signal("resume");
    }
  }
}
