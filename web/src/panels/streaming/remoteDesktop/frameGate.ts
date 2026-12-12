const FRAMEBUFFER_UPDATE_REQUEST = 3;
const FRAMEBUFFER_UPDATE_REQUEST_LENGTH = 10;

interface Sendable {
  send(data: string | ArrayBufferLike | Blob | ArrayBufferView): void;
}

export interface FrameRequestGate {
  arm(): void;
  setPaused(paused: boolean): void;
}

function isFrameRequest(data: unknown): data is ArrayBufferView {
  if (!ArrayBuffer.isView(data)) return false;
  if (data.byteLength !== FRAMEBUFFER_UPDATE_REQUEST_LENGTH) return false;
  const bytes = new Uint8Array(data.buffer, data.byteOffset, data.byteLength);
  return bytes[0] === FRAMEBUFFER_UPDATE_REQUEST;
}

function copy(data: ArrayBufferView): Uint8Array {
  return new Uint8Array(
    data.buffer.slice(data.byteOffset, data.byteOffset + data.byteLength),
  );
}

// Held requests collapse into one: it stays a full refresh if any of them asked
// for one (e.g. after a resize), and covers the union of their rectangles.
function mergeRequests(held: Uint8Array, next: Uint8Array): Uint8Array {
  const a = new DataView(held.buffer);
  const b = new DataView(next.buffer);
  const x = Math.min(a.getUint16(2), b.getUint16(2));
  const y = Math.min(a.getUint16(4), b.getUint16(4));
  const right = Math.max(
    a.getUint16(2) + a.getUint16(6),
    b.getUint16(2) + b.getUint16(6),
  );
  const bottom = Math.max(
    a.getUint16(4) + a.getUint16(8),
    b.getUint16(4) + b.getUint16(8),
  );
  const out = new Uint8Array(FRAMEBUFFER_UPDATE_REQUEST_LENGTH);
  const view = new DataView(out.buffer);
  out[0] = FRAMEBUFFER_UPDATE_REQUEST;
  out[1] = held[1] && next[1] ? 1 : 0;
  view.setUint16(2, x);
  view.setUint16(4, y);
  view.setUint16(6, Math.min(0xffff, right - x));
  view.setUint16(8, Math.min(0xffff, bottom - y));
  return out;
}

// An RFB client only receives a new frame after it asks for one, and noVNC
// sends each FramebufferUpdateRequest on its own. While a desktop is hidden the
// gate holds requests back, so the server stops pushing frames and the browser
// stops decoding them; showing the desktop sends one merged request and the
// stream resumes with whatever changed. It is armed only after the handshake,
// when the message framing is known. Servers that negotiated ContinuousUpdates
// push without requests, so the gate has no effect on them.
export function gateFrameRequests(socket: Sendable): FrameRequestGate {
  const send = socket.send.bind(socket);
  let armed = false;
  let paused = false;
  let held: Uint8Array | null = null;

  socket.send = (data) => {
    if (armed && paused && isFrameRequest(data)) {
      const request = copy(data);
      held = held ? mergeRequests(held, request) : request;
      return;
    }
    send(data);
  };

  return {
    arm() {
      armed = true;
    },
    setPaused(next) {
      paused = next;
      if (paused || !held) return;
      const request = held;
      held = null;
      send(request);
    },
  };
}
