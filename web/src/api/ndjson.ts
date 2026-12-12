export class StreamStalledError extends Error {
  constructor(message = "The stream stopped responding.") {
    super(message);
    this.name = "StreamStalledError";
  }
}

export interface ReadNDJSONOptions {
  /** Abort the read when no bytes arrive for this long. 0 disables it. */
  stallTimeoutMs?: number;
  /** While true, silence is expected and the stall timer keeps re-arming. */
  isIdleExpected?: () => boolean;
  stalledMessage?: string;
}

export interface ReadNDJSONResult {
  events: number;
  skipped: number;
}

function readWithWatchdog<T>(
  read: Promise<T>,
  timeoutMs: number,
  isIdleExpected: () => boolean,
  message?: string,
): Promise<T> {
  if (timeoutMs <= 0) return read;
  return new Promise<T>((resolve, reject) => {
    let timer: ReturnType<typeof setTimeout>;
    const arm = () => {
      timer = setTimeout(() => {
        if (isIdleExpected()) arm();
        else reject(new StreamStalledError(message));
      }, timeoutMs);
    };
    arm();
    read.then(
      (value) => {
        clearTimeout(timer);
        resolve(value);
      },
      (err: unknown) => {
        clearTimeout(timer);
        reject(err);
      },
    );
  });
}

/**
 * Reads newline-delimited JSON. A line that is not valid JSON is skipped so a
 * single corrupt frame cannot end the stream; a final line without a trailing
 * newline is still delivered.
 */
export async function readNDJSON<T>(
  body: ReadableStream<Uint8Array>,
  onEvent: (event: T) => void,
  options: ReadNDJSONOptions = {},
): Promise<ReadNDJSONResult> {
  const reader = body.getReader();
  const decoder = new TextDecoder();
  const result: ReadNDJSONResult = { events: 0, skipped: 0 };
  let buffer = "";

  const emit = (line: string): void => {
    const trimmed = line.trim();
    if (!trimmed) return;
    let event: T;
    try {
      event = JSON.parse(trimmed) as T;
    } catch {
      result.skipped++;
      return;
    }
    if (event === null || typeof event !== "object") {
      result.skipped++;
      return;
    }
    result.events++;
    onEvent(event);
  };

  const drain = (from: number): void => {
    let start = 0;
    let search = from;
    for (;;) {
      const end = buffer.indexOf("\n", search);
      if (end < 0) break;
      emit(buffer.slice(start, end));
      start = end + 1;
      search = start;
    }
    if (start > 0) buffer = buffer.slice(start);
  };

  try {
    for (;;) {
      const { value, done } = await readWithWatchdog(
        reader.read(),
        options.stallTimeoutMs ?? 0,
        options.isIdleExpected ?? (() => false),
        options.stalledMessage,
      );
      if (done) break;
      const scanned = buffer.length;
      buffer += decoder.decode(value, { stream: true });
      drain(scanned);
    }
    const scanned = buffer.length;
    buffer += decoder.decode();
    drain(scanned);
    emit(buffer);
    buffer = "";
    return result;
  } catch (err) {
    await reader.cancel().catch(() => undefined);
    throw err;
  } finally {
    try {
      reader.releaseLock();
    } catch {
      /* a read may still be settling after cancel */
    }
  }
}
