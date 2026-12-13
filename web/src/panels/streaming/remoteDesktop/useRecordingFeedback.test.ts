import { nextTick, ref } from "vue";
import { expect, it, vi } from "vitest";

const notify = {
  info: vi.fn(),
  success: vi.fn(),
  error: vi.fn(),
  warn: vi.fn(),
};
vi.mock("@/composables/useNotify", () => ({ useNotify: () => notify }));

const { useRecordingFeedback } = await import("./useRecordingFeedback");

it("announces recording start, save and failure", async () => {
  const recording = ref(false);
  const failed = ref(false);
  useRecordingFeedback(recording, failed);

  recording.value = true;
  await nextTick();
  expect(notify.info).toHaveBeenCalledWith(
    "Recording started",
    expect.any(String),
  );

  recording.value = false;
  await nextTick();
  expect(notify.success).toHaveBeenCalledWith(
    "Recording saved",
    expect.any(String),
  );

  recording.value = true;
  await nextTick();
  failed.value = true;
  recording.value = false;
  await nextTick();
  expect(notify.error).toHaveBeenCalledWith(
    "Recording failed",
    expect.any(String),
  );
  expect(notify.success).toHaveBeenCalledTimes(1);
});

it("says how much was kept when the size cap ended the recording", async () => {
  const recording = ref(true);
  const failed = ref(false);
  const truncatedAt = ref<number | null>(null);
  useRecordingFeedback(recording, failed, truncatedAt);
  notify.success.mockClear();

  truncatedAt.value = 3 * 1024 * 1024 * 1024;
  recording.value = false;
  await nextTick();
  expect(notify.warn).toHaveBeenCalledWith(
    "Recording limit reached",
    expect.stringContaining("Saved up to 3.0 GiB"),
  );
  expect(notify.success).not.toHaveBeenCalled();
});
