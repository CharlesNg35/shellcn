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

// An RFB client only receives a new frame after it asks for one, and noVNC
// sends each FramebufferUpdateRequest on its own. While a desktop is hidden the
// gate holds the latest request back, so the server stops pushing frames and
// the browser stops decoding them; showing the desktop sends it and the stream
// resumes with whatever changed. It is armed only after the handshake, when the
// message framing is known.
export function gateFrameRequests(socket: Sendable): FrameRequestGate {
  const send = socket.send.bind(socket);
  let armed = false;
  let paused = false;
  let held: Uint8Array | null = null;

  socket.send = (data) => {
    if (armed && paused && isFrameRequest(data)) {
      held = new Uint8Array(
        data.buffer.slice(data.byteOffset, data.byteOffset + data.byteLength),
      );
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
