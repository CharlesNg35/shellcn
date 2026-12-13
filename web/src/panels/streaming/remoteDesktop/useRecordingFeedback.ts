import { formatBytes as formatSize } from "@/lib/format";
import { watch, type Ref } from "vue";
import { useNotify } from "@/composables/useNotify";

// Announces desktop recording transitions so a start, save or failure is never
// silent.
export function useRecordingFeedback(
  recording: Ref<boolean>,
  failed: Ref<boolean>,
  truncatedAt?: Ref<number | null>,
): void {
  const notify = useNotify();
  watch(recording, (now, before) => {
    if (now && !before)
      notify.info(
        "Recording started",
        "This desktop session is being recorded.",
      );
    if (!now && before && !failed.value) {
      const kept = truncatedAt?.value;
      if (kept != null)
        notify.warn(
          "Recording limit reached",
          `Saved up to ${formatSize(kept)}. Find it under Recordings.`,
        );
      else notify.success("Recording saved", "Find it under Recordings.");
    }
  });
  watch(failed, (now) => {
    if (now)
      notify.error(
        "Recording failed",
        "The desktop recording could not be saved.",
      );
  });
}
