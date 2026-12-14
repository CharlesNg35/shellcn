import type { Page } from "@playwright/test";
import { uniqueName } from "../fixtures";
import {
  measureFrames,
  smoothness,
  SMOOTH_MAX_BUSY_SHARE,
  SMOOTH_WORST_FRAME_MS,
} from "../observability";
import { liveShot } from "../screens";
import { expect, test } from "../smoke";
import { FakeProvider } from "./ai-fake-provider";

async function csrf(page: Page): Promise<string> {
  const me = await page.request.get("/api/auth/me");
  return ((await me.json()) as { csrfToken: string }).csrfToken;
}

// Registers the fake endpoint as the user's provider and makes it the default
// the chat picks for a new connection.
async function useFakeProvider(page: Page, baseUrl: string): Promise<string> {
  await page.goto("/");
  const res = await page.request.post("/api/me/ai/config", {
    headers: { "X-CSRF-Token": await csrf(page) },
    data: {
      kind: "openai_compatible",
      name: uniqueName("live-fake-ai"),
      baseUrl,
      model: "fake-model",
    },
  });
  expect(res.ok(), await res.text()).toBe(true);
  const { id } = (await res.json()) as { id: string };
  await page.evaluate(
    (providerId) =>
      localStorage.setItem(
        "shellcn:ai:last-provider",
        JSON.stringify(providerId),
      ),
    id,
  );
  return id;
}

async function removeProvider(page: Page, id: string): Promise<void> {
  await page.request.delete(`/api/me/ai/config/${id}`, {
    headers: { "X-CSRF-Token": await csrf(page) },
  });
}

const provider = new FakeProvider();
let baseUrl = "";
test.beforeAll(async () => {
  baseUrl = await provider.start();
});
test.afterAll(async () => {
  await provider.stop();
});

test("ai chat: provider failures read as actionable messages and regenerate replaces the answer", async ({
  page,
  connectLive,
  issues,
}) => {
  // The failed turn's stream stays a 200; only the provider call fails.
  issues.allow(/Failed to load resource/);
  const providerId = await useFakeProvider(page, baseUrl);
  try {
    await connectLive("ssh");
    await page.getByRole("button", { name: "Open AI assistant" }).click();
    const drawer = page.getByRole("dialog").filter({
      has: page.getByRole("textbox", { name: "Message" }),
    });
    const composer = drawer.getByRole("textbox", { name: "Message" });

    provider.script(
      { kind: "status", status: 500, message: "upstream model overloaded" },
      { kind: "status", status: 401, message: "bad key" },
      { kind: "answer", text: "First answer" },
      { kind: "answer", text: "Second answer" },
    );
    const prompt = `What is up ${Date.now().toString(36)}?`;
    await composer.fill(prompt);
    await composer.press("Enter");
    await expect(
      drawer.getByText(
        "The provider is unavailable (upstream model overloaded). Try again later.",
      ),
    ).toBeVisible();
    await expect(drawer.getByText(/status code/)).toHaveCount(0);
    await liveShot(page, "ai-chat-error-5xx");

    await drawer.getByRole("button", { name: "Retry" }).click();
    await expect(
      drawer.getByText(
        "The provider rejected the API key. Check the key in the provider settings.",
      ),
    ).toBeVisible();
    await liveShot(page, "ai-chat-error-401");

    await drawer.getByRole("button", { name: "Retry" }).click();
    await expect(drawer.getByText("First answer")).toBeVisible();

    const answer = drawer.locator('[data-role="assistant"]').last();
    await answer.hover();
    await answer.getByRole("button", { name: "Regenerate answer" }).click();
    await expect(drawer.getByText("Second answer")).toBeVisible();
    await expect(drawer.getByText("First answer")).toHaveCount(0);
    await liveShot(page, "ai-chat-regenerated");

    await expect(drawer.getByText(prompt, { exact: true })).toHaveCount(1);
    for (const request of provider.requests) {
      expect(provider.userPrompts(request)).toEqual([prompt]);
    }

    // The stored history holds the prompt once and only the new answer.
    const connId = new URL(page.url()).pathname.split("/")[2];
    const list = await page.request.get(
      `/api/connections/${connId}/ai/conversations`,
    );
    const [conversation] = (await list.json()) as { id: string }[];
    const stored = await page.request.get(
      `/api/connections/${connId}/ai/conversations/${conversation.id}`,
    );
    const { page: history } = (await stored.json()) as {
      page: { messages: { role: string; content: string }[] };
    };
    expect(history.messages.map((m) => [m.role, m.content])).toEqual([
      ["user", prompt],
      ["assistant", "Second answer"],
    ]);
  } finally {
    await removeProvider(page, providerId);
  }
});

test("ai chat: the assistant opens on the composer, an action prompt takes focus, Escape rejects it, and closing keeps it pending", async ({
  page,
  connectLive,
}) => {
  const providerId = await useFakeProvider(page, baseUrl);
  try {
    await connectLive("ssh");
    await page
      .getByRole("button", { name: "Edit connection", exact: true })
      .first()
      .click();
    const edit = page.getByRole("dialog", { name: /Edit connection/i });
    await edit.getByRole("combobox", { name: "AI assistant access" }).click();
    await page.getByRole("option", { name: "Read & write" }).click();
    await edit.getByRole("button", { name: "Save changes" }).click();
    await expect(edit).toBeHidden();

    const launcher = page.getByRole("button", { name: /Open AI assistant/ });
    await launcher.click();
    const drawer = page.getByRole("dialog").filter({
      has: page.getByRole("textbox", { name: "Message" }),
    });
    const composer = drawer.getByRole("textbox", { name: "Message" });
    await expect(composer).toBeFocused();

    const ask = async () => {
      provider.script(
        {
          kind: "tool",
          name: /snippet_create$/,
          args: { name: "live-focus", body: "uptime" },
        },
        { kind: "answer", text: "Done" },
      );
      await composer.fill(`Save a snippet ${Date.now().toString(36)}`);
      await composer.press("Enter");
      const prompt = drawer.getByRole("alertdialog", {
        name: "Confirm assistant action",
      });
      await expect(prompt).toBeVisible();
      return prompt;
    };

    let prompt = await ask();
    await expect(prompt).toBeFocused();
    await liveShot(page, "ai-confirm-focused");
    await page.keyboard.press("Escape");
    await expect(prompt).toBeHidden();
    await expect(drawer).toBeVisible();
    await expect(composer).toBeFocused();

    prompt = await ask();
    await composer.focus();
    await page.keyboard.press("Escape");
    await expect(drawer).toBeHidden();
    await expect(
      page.getByText("Assistant action waiting for approval").first(),
    ).toBeVisible();
    const waiting = page.getByRole("button", {
      name: "Open AI assistant, an action is waiting for approval",
    });
    await expect(waiting).toBeVisible();
    await liveShot(page, "ai-confirm-kept");

    await waiting.click();
    await expect(prompt).toBeFocused();
    await prompt.getByRole("button", { name: "Approve" }).click();
    await expect(drawer.getByText("Done")).toBeVisible();
    await expect(composer).toBeFocused();

    // An action that arrives after the drawer was closed is announced, and
    // the toast opens the assistant on it.
    provider.script(
      {
        kind: "tool",
        name: /snippet_create$/,
        args: { name: "live-late", body: "uptime" },
        delayMs: 1500,
      },
      { kind: "answer", text: "Late done" },
    );
    await composer.fill(`Save another ${Date.now().toString(36)}`);
    await composer.press("Enter");
    await page.keyboard.press("Escape");
    await expect(drawer).toBeHidden();
    const toast = page
      .getByRole("alert")
      .filter({ hasText: "Assistant action waiting for approval" })
      .last();
    await expect(toast).toBeVisible();
    await expect(waiting).toBeVisible();
    await page.waitForTimeout(600);
    await liveShot(page, "ai-confirm-arrived-closed");
    await toast.getByRole("button", { name: "Open assistant" }).click();
    await expect(prompt).toBeFocused();
    await prompt.getByRole("button", { name: "Approve" }).click();
    await expect(drawer.getByText("Late done")).toBeVisible();
  } finally {
    await removeProvider(page, providerId);
  }
});

// About 50,000 characters of markdown: headings, lists and code, as a long
// generated answer would carry.
function longMarkdown(): string {
  const parts: string[] = [];
  for (let i = 1; parts.join("").length < 50_000; i++) {
    parts.push(
      `## Section ${i}\n\nThe service on node-${i} restarted after its health check failed twice; the logs show a slow disk.\n\n- check \`journalctl -u app-${i}\`\n- compare latency with node-${i + 1}\n\n\`\`\`sh\nsystemctl status app-${i}\n\`\`\`\n\n`,
    );
  }
  return `${parts.join("")}Stream end marker.`;
}

interface StreamFrames {
  idleFps: number;
  fps: number;
  worstFrameMs: number;
  busyShare: number;
}

// Streams a long answer in 8-character deltas at about 850 a second (some 20
// times a real model) and measures frames in the drawer, idle and mid-stream.
async function streamLongAnswer(
  page: Page,
  connectLive: (protocol: "ssh") => Promise<unknown>,
): Promise<StreamFrames> {
  const providerId = await useFakeProvider(page, baseUrl);
  try {
    await connectLive("ssh");
    await page.getByRole("button", { name: "Open AI assistant" }).click();
    const drawer = page.getByRole("dialog").filter({
      has: page.getByRole("textbox", { name: "Message" }),
    });
    const composer = drawer.getByRole("textbox", { name: "Message" });
    await expect(composer).toBeVisible();
    const idle = await measureFrames(page, 2000);

    provider.script({
      kind: "stream",
      text: longMarkdown(),
      deltaChars: 8,
      perSecond: 850,
    });
    await composer.fill(`Summarise the incident ${Date.now().toString(36)}`);
    await composer.press("Enter");
    await expect(drawer.getByText("Section 1", { exact: true })).toBeVisible();

    const windowMs = 4000;
    const streaming = smoothness(await measureFrames(page, windowMs), windowMs);
    // The answer is still arriving after the window, so it measured the stream.
    await expect(drawer.getByText("Stream end marker.")).toHaveCount(0);
    const frames = { idleFps: idle.fps, ...streaming };
    console.log("ai chat streaming frames", JSON.stringify(frames));
    test.info().annotations.push({
      type: "frames",
      description: JSON.stringify(frames),
    });

    await expect(drawer.getByText("Stream end marker.")).toBeVisible({
      timeout: 30_000,
    });
    await liveShot(page, "ai-chat-long-stream");
    return frames;
  } finally {
    await removeProvider(page, providerId);
  }
}

test("ai chat: a long answer streamed far faster than a real model keeps the drawer responsive", async ({
  page,
  connectLive,
}) => {
  const frames = await streamLongAnswer(page, connectLive);
  expect(frames.worstFrameMs).toBeLessThan(SMOOTH_WORST_FRAME_MS);
  expect(frames.busyShare).toBeLessThan(SMOOTH_MAX_BUSY_SHARE);
});

test("ai chat: a long answer streamed far faster than a real model holds the frame rate", async ({
  page,
  connectLive,
}) => {
  test.fail(
    true,
    "LIVE-017: the drawer drops to about a third of its idle frame rate while streaming",
  );
  const frames = await streamLongAnswer(page, connectLive);
  // Raw fps depends on the machine, so the stream is held to the idle rate
  // measured on the same page.
  expect(frames.fps).toBeGreaterThanOrEqual(frames.idleFps * 0.6);
});
