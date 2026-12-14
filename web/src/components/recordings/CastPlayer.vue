<script setup lang="ts">
import { nextTick, onBeforeUnmount, onMounted, ref, useId, watch } from "vue";
import Button from "primevue/button";
import { formatDurationSeconds } from "@/lib/format";
import AppIcon from "../AppIcon.vue";
import SkeletonList from "../SkeletonList.vue";
import PlayerBar from "./PlayerBar.vue";

const props = defineProps<{
  src: string;
  downloadSrc: string;
  downloadName: string;
  label: string;
}>();

interface AsciinemaPlayer {
  dispose(): void;
  getCurrentTime(): number;
  seek(location: number | string): Promise<unknown>;
  addEventListener(
    name: "error" | "playing" | "pause" | "ended",
    handler: () => void,
  ): void;
}

const container = ref<HTMLElement | null>(null);
const retryButton = ref<{ $el: HTMLElement } | null>(null);
const loading = ref(true);
const failed = ref(false);
const rate = ref(1);
const status = ref("");
const hintId = useId();
let player: AsciinemaPlayer | null = null;
let playing = false;

function at(): string {
  return formatDurationSeconds(player?.getCurrentTime() ?? 0);
}

// The player's own seek bar is a plain element a screen reader cannot read,
// so play, pause and the end are announced, and Home and End jump to either
// end of the recording, which its own shortcuts do not offer.
function onKey(e: KeyboardEvent): void {
  if (!player || e.altKey || e.ctrlKey || e.metaKey) return;
  if (e.key === "Home") void player.seek(0);
  else if (e.key === "End") void player.seek("100%");
  else return;
  e.preventDefault();
}

function dispose(): void {
  try {
    player?.dispose();
  } catch {
    /* already disposed */
  }
  player = null;
  playing = false;
}

// A failure moves focus to Retry, or it would fall to the page behind the
// modal when the player is removed.
function fail(): void {
  failed.value = true;
  void nextTick(() => retryButton.value?.$el.focus());
}

// The player takes its speed only when created, so a new speed recreates it
// at the same position, leaving focus on the speed control that changed it.
async function mount(
  startAt = 0,
  autoPlay = false,
  takeFocus = true,
): Promise<void> {
  dispose();
  if (!container.value) return;
  loading.value = true;
  failed.value = false;
  try {
    const asciinema = await import("asciinema-player");
    await import("asciinema-player/dist/bundle/asciinema-player.css");
    if (!container.value) return;
    const created = asciinema.create(props.src, container.value, {
      // Fitting both ways keeps the player's controls on screen in a short
      // window; the container's height is capped to the viewport.
      fit: "both",
      // Always shown: keyboard users and reviewers need the time and the
      // seek bar without hovering first.
      controls: true,
      idleTimeLimit: 2,
      preload: true,
      speed: rate.value,
      startAt,
      autoPlay,
    }) as AsciinemaPlayer;
    player = created;
    created.addEventListener("error", () => {
      if (player === created) fail();
    });
    created.addEventListener("playing", () => {
      playing = true;
      status.value = "Playing";
    });
    created.addEventListener("pause", () => {
      playing = false;
      status.value = `Paused at ${at()}`;
    });
    created.addEventListener("ended", () => {
      playing = false;
      status.value = "Ended";
    });
    const target = container.value.querySelector<HTMLElement>("[tabindex]");
    // The dialog focuses its [autofocus] element once it has opened, which
    // would otherwise take focus from a player that was ready first.
    target?.setAttribute("autofocus", "");
    if (takeFocus) target?.focus();
  } catch {
    fail();
  } finally {
    loading.value = false;
  }
}

function retry(): void {
  void mount();
}

watch(rate, () => {
  const at = player?.getCurrentTime() ?? 0;
  void mount(at, playing, false);
});

onMounted(() => void mount());
watch(
  () => props.src,
  () => void mount(),
);
onBeforeUnmount(dispose);
</script>

<template>
  <div
    class="overflow-hidden rounded-lg border border-surface-200 dark:border-surface-700"
  >
    <div class="bg-[#0b0f17]">
      <SkeletonList v-if="loading" :rows="8" />
      <div
        v-if="failed"
        role="alert"
        class="flex flex-col items-center gap-3 px-6 py-10 text-center text-sm text-surface-200"
      >
        <p>This recording could not be loaded.</p>
        <Button
          ref="retryButton"
          autofocus
          size="small"
          severity="secondary"
          @click="retry"
        >
          <AppIcon :icon="{ type: 'lucide', value: 'refresh-cw' }" :size="14" />
          Retry
        </Button>
      </div>
      <div
        v-show="!failed"
        ref="container"
        role="region"
        :aria-label="label"
        :aria-describedby="hintId"
        class="h-[min(calc(100dvh-15rem),75vw)] w-full"
        @keydown="onKey"
      />
      <p :id="hintId" class="sr-only">
        Space plays or pauses. Left and right arrows seek. Home and End jump to
        the start and the end.
      </p>
      <span role="status" class="sr-only">{{ status }}</span>
    </div>
    <PlayerBar
      v-model:rate="rate"
      :disabled="failed"
      :download-href="downloadSrc"
      :download-name="downloadName"
    />
  </div>
</template>
