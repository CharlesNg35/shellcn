export const FLOW_HIGH_WATERMARK = 512 * 1024;
export const FLOW_LOW_WATERMARK = 64 * 1024;
export const PENDING_OUTPUT_LIMIT = 2 * 1024 * 1024;
// The server holds output once its credit window is unacknowledged, so how
// often a terminal acks sets its pace: a visible one acks as it renders, a
// hidden one hands credit back slowly so its output cannot starve the visible
// terminal of the main thread.
export const ACK_STEP = 32 * 1024;
export const ACK_MIN = 4 * 1024;
export const HIDDEN_ACK_BYTES = 16 * 1024;
export const HIDDEN_ACK_MS = 250;

export type FlowSignal = "pause" | "resume";

// Where a frame sits in its socket's output, as the stream store numbers it.
export interface FrameMark {
  socket?: number;
  end?: number;
}

export interface WriteTarget {
  write(data: string, callback?: () => void): void;
}

// TerminalOutput feeds stream frames to xterm with watermark flow control: once
// more than the high watermark is queued but not yet parsed, it asks the server
// to pause the upstream, and resumes when xterm has caught up. Frames that arrive
// before the terminal exists are held up to a byte cap (oldest dropped) without
// pausing: if the terminal never loads, nothing would ever resume the upstream.
//
// It also acknowledges, by byte offset in the socket's output, what xterm has
// parsed; the server's credit window keeps the rest upstream, where Ctrl+C can
// still stop it, rather than in socket buffers the page cannot see or pause.
export class TerminalOutput {
  private target: WriteTarget | null = null;
  private pending: { data: string; mark: FrameMark }[] = [];
  private pendingBytes = 0;
  private inflight = 0;
  private paused = false;
  private disposed = false;
  private epoch = 0;
  private readonly signal: (s: FlowSignal) => boolean;
  private readonly ack: (bytes: number) => boolean;
  private socket: number | undefined;
  private parsed = 0;
  private acked = 0;
  private visible = true;
  private hiddenTimer: ReturnType<typeof setTimeout> | undefined;

  constructor(
    signal: (s: FlowSignal) => boolean,
    ack: (bytes: number) => boolean = () => false,
  ) {
    this.signal = signal;
    this.ack = ack;
  }

  setVisible(visible: boolean): void {
    if (this.visible === visible) return;
    this.visible = visible;
    this.stopHiddenTimer();
    this.acknowledge();
  }

  get isPaused(): boolean {
    return this.paused;
  }

  get backlog(): number {
    return this.inflight + this.pendingBytes;
  }

  write(data: string, mark: FrameMark = {}): void {
    if (this.disposed || !data) return;
    if (mark.socket !== undefined && mark.socket !== this.socket) {
      this.socket = mark.socket;
      this.parsed = 0;
      this.acked = 0;
    }
    if (!this.target) {
      this.hold(data, mark);
      return;
    }
    this.send(this.target, data, mark);
  }

  attach(target: WriteTarget): void {
    if (this.disposed) return;
    this.target = target;
    const held = this.pending;
    this.pending = [];
    this.pendingBytes = 0;
    for (const { data, mark } of held) this.send(target, data, mark);
    this.checkLow();
  }

  // A new upstream session starts unpaused, so any in-flight accounting from the
  // previous one is void.
  reset(): void {
    this.epoch += 1;
    this.inflight = 0;
    this.paused = false;
    this.socket = undefined;
    this.parsed = 0;
    this.acked = 0;
    this.stopHiddenTimer();
  }

  dispose(): void {
    if (this.disposed) return;
    this.disposed = true;
    this.stopHiddenTimer();
    this.target = null;
    this.pending = [];
    this.pendingBytes = 0;
    this.inflight = 0;
    if (this.paused) {
      this.paused = false;
      this.signal("resume");
    }
  }

  private hold(data: string, mark: FrameMark): void {
    this.pending.push({ data, mark });
    this.pendingBytes += data.length;
    while (
      this.pendingBytes > PENDING_OUTPUT_LIMIT &&
      this.pending.length > 1
    ) {
      this.pendingBytes -= this.pending.shift()!.data.length;
    }
  }

  private send(target: WriteTarget, data: string, mark: FrameMark): void {
    const epoch = this.epoch;
    this.inflight += data.length;
    target.write(data, () => {
      if (epoch !== this.epoch || this.disposed) return;
      this.inflight = Math.max(0, this.inflight - data.length);
      if (mark.end !== undefined && mark.socket === this.socket)
        this.parsed = Math.max(this.parsed, mark.end);
      this.checkLow();
      this.acknowledge();
    });
    this.checkHigh();
  }

  private acknowledge(): void {
    const owed = this.parsed - this.acked;
    if (owed <= 0) return;
    if (!this.visible) {
      this.hiddenTimer ??= setTimeout(() => {
        this.hiddenTimer = undefined;
        if (this.disposed || this.visible) return;
        this.sendAck(Math.min(this.parsed, this.acked + HIDDEN_ACK_BYTES));
        this.acknowledge();
      }, HIDDEN_ACK_MS);
      return;
    }
    if (owed >= ACK_STEP || (this.inflight === 0 && owed >= ACK_MIN))
      this.sendAck(this.parsed);
  }

  private sendAck(bytes: number): void {
    if (this.ack(bytes)) this.acked = bytes;
  }

  private stopHiddenTimer(): void {
    clearTimeout(this.hiddenTimer);
    this.hiddenTimer = undefined;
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
