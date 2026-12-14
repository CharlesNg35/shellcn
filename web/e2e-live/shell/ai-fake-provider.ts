import { createServer, type Server, type ServerResponse } from "node:http";
import type { AddressInfo } from "node:net";

export interface ChatRequestBody {
  messages: { role: string; content: string }[];
  tools?: { function: { name: string } }[];
}

export type Reply =
  | { kind: "answer"; text: string }
  | { kind: "status"; status: number; message: string }
  // Streams text in deltaChars-sized deltas at about perSecond deltas a second.
  | { kind: "stream"; text: string; deltaChars: number; perSecond: number }
  // Calls the first offered tool whose name matches, after delayMs.
  | {
      kind: "tool";
      name: RegExp;
      args: Record<string, unknown>;
      delayMs?: number;
    };

function chunk(delta: object, finish: string | null): string {
  return `data: ${JSON.stringify({
    id: "c",
    object: "chat.completion.chunk",
    created: 0,
    model: "fake-model",
    choices: [{ index: 0, delta, finish_reason: finish }],
  })}\n\n`;
}

function callTool(
  res: ServerResponse,
  body: ChatRequestBody,
  reply: Extract<Reply, { kind: "tool" }>,
  callId: string,
): void {
  const name =
    body.tools?.map((t) => t.function.name).find((n) => reply.name.test(n)) ??
    "missing_tool";
  res.write(
    chunk(
      {
        role: "assistant",
        tool_calls: [
          {
            index: 0,
            id: callId,
            type: "function",
            function: { name, arguments: JSON.stringify(reply.args) },
          },
        ],
      },
      null,
    ),
  );
  res.write(chunk({}, "tool_calls"));
  res.end("data: [DONE]\n\n");
}

function streamText(
  res: ServerResponse,
  reply: Extract<Reply, { kind: "stream" }>,
): void {
  const deltas: string[] = [];
  for (let i = 0; i < reply.text.length; i += reply.deltaChars) {
    deltas.push(reply.text.slice(i, i + reply.deltaChars));
  }
  res.write(chunk({ role: "assistant", content: "" }, null));
  const tickMs = 10;
  const perTick = Math.max(1, Math.round((reply.perSecond * tickMs) / 1000));
  let next = 0;
  const timer = setInterval(() => {
    const batch = deltas.slice(next, next + perTick);
    next += batch.length;
    res.write(batch.map((d) => chunk({ content: d }, null)).join(""));
    if (next >= deltas.length) {
      clearInterval(timer);
      res.write(chunk({}, "stop"));
      res.end("data: [DONE]\n\n");
    }
  }, tickMs);
  res.on("close", () => clearInterval(timer));
}

// A minimal OpenAI-compatible endpoint: it answers each chat completion with
// the next scripted reply and records what the model was sent.
export class FakeProvider {
  readonly requests: ChatRequestBody[] = [];
  private replies: Reply[] = [];
  private server: Server | null = null;

  script(...replies: Reply[]): void {
    this.replies.push(...replies);
  }

  async start(): Promise<string> {
    this.server = createServer((req, res) => {
      let raw = "";
      req.on("data", (data: Buffer) => (raw += data.toString()));
      req.on("end", () => {
        if (req.method === "GET" && req.url?.endsWith("/models")) {
          res.writeHead(200, { "Content-Type": "application/json" });
          res.end(JSON.stringify({ data: [{ id: "fake-model" }] }));
          return;
        }
        if (!req.url?.endsWith("/chat/completions")) {
          res.writeHead(404).end();
          return;
        }
        const body = JSON.parse(raw) as ChatRequestBody;
        if (body.tools?.length) this.requests.push(body);
        // A request that offers no tools is a side call (the conversation
        // title); it must not take a reply scripted for the chat.
        const reply: Reply = body.tools?.length
          ? (this.replies.shift() ?? { kind: "answer", text: "ok" })
          : { kind: "answer", text: "Fake title" };
        if (reply.kind === "status") {
          res.writeHead(reply.status, { "Content-Type": "application/json" });
          res.end(JSON.stringify({ error: { message: reply.message } }));
          return;
        }
        res.writeHead(200, { "Content-Type": "text/event-stream" });
        if (reply.kind === "stream") {
          streamText(res, reply);
          return;
        }
        if (reply.kind === "tool") {
          const callId = `call_${this.requests.length}`;
          setTimeout(
            () => callTool(res, body, reply, callId),
            reply.delayMs ?? 0,
          );
          return;
        }
        res.write(chunk({ role: "assistant", content: reply.text }, null));
        res.write(chunk({}, "stop"));
        res.end("data: [DONE]\n\n");
      });
    });
    await new Promise<void>((resolve) =>
      this.server!.listen(0, "127.0.0.1", resolve),
    );
    const { port } = this.server.address() as AddressInfo;
    return `http://127.0.0.1:${port}`;
  }

  async stop(): Promise<void> {
    await new Promise<void>((resolve) => this.server?.close(() => resolve()));
  }

  userPrompts(request: ChatRequestBody): string[] {
    return request.messages
      .filter((m) => m.role === "user")
      .map((m) => m.content);
  }
}
