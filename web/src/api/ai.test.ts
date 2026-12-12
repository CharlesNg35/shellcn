import { afterEach, describe, expect, it, vi } from "vitest";
import { streamAiTurn, type AiTurnStreamEvent } from "./ai";

function ndjson(lines: string[]): Response {
  const body = new ReadableStream<Uint8Array>({
    start(controller) {
      const enc = new TextEncoder();
      for (const line of lines) controller.enqueue(enc.encode(line + "\n"));
      controller.close();
    },
  });
  return new Response(body, {
    status: 200,
    headers: { "X-ShellCN-AI-Turn-ID": "turn-1" },
  });
}

describe("streamAiTurn", () => {
  afterEach(() => vi.unstubAllGlobals());

  it("consumes heartbeat pings without passing them on", async () => {
    vi.stubGlobal(
      "fetch",
      vi.fn(async () =>
        ndjson([
          '{"type":"turn","turnId":"turn-1"}',
          '{"type":"ping"}',
          '{"type":"text_delta","text":"hi"}',
          '{"type":"ping"}',
          '{"type":"done"}',
        ]),
      ),
    );
    const events: AiTurnStreamEvent[] = [];
    await streamAiTurn(
      "c1",
      { content: "hello", providerId: "", conversationId: "" },
      {
        signal: new AbortController().signal,
        onEvent: (e) => events.push(e),
      },
    );
    expect(events.map((e) => e.type)).toEqual(["turn", "text_delta", "done"]);
  });
});
