import { createServer, type Server } from "node:http";
import type { AddressInfo } from "node:net";

export interface ChatRequestBody {
  messages: { role: string; content: string }[];
  tools?: { function: { name: string } }[];
}

export type Reply =
  | { kind: "answer"; text: string }
  | { kind: "status"; status: number; message: string }
  // Calls the first offered tool whose name matches.
  | { kind: "tool"; name: RegExp; args: Record<string, unknown> };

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
      req.on("data", (chunk: Buffer) => (raw += chunk.toString()));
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
        this.requests.push(body);
        const reply = this.replies.shift() ?? { kind: "answer", text: "ok" };
        if (reply.kind === "status") {
          res.writeHead(reply.status, { "Content-Type": "application/json" });
          res.end(JSON.stringify({ error: { message: reply.message } }));
          return;
        }
        res.writeHead(200, { "Content-Type": "text/event-stream" });
        const chunk = (delta: object, finish: string | null) =>
          `data: ${JSON.stringify({
            id: "c",
            object: "chat.completion.chunk",
            created: 0,
            model: "fake-model",
            choices: [{ index: 0, delta, finish_reason: finish }],
          })}\n\n`;
        if (reply.kind === "tool") {
          const name =
            body.tools
              ?.map((t) => t.function.name)
              .find((n) => reply.name.test(n)) ?? "missing_tool";
          res.write(
            chunk(
              {
                role: "assistant",
                tool_calls: [
                  {
                    index: 0,
                    id: `call_${this.requests.length}`,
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
