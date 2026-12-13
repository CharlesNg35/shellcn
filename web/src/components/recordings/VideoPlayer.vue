<script setup lang="ts">
import { ref, watch } from "vue";
import Button from "primevue/button";
import AppIcon from "../AppIcon.vue";
import PlayerBar from "./PlayerBar.vue";

const props = defineProps<{
  src: string;
  downloadSrc: string;
  downloadName: string;
}>();
const failed = ref(false);
const attempt = ref(0);
const video = ref<HTMLVideoElement | null>(null);
const rate = ref(1);

watch(rate, (value) => {
  if (video.value) video.value.playbackRate = value;
});
watch(
  () => props.src,
  () => {
    failed.value = false;
  },
);

function retry(): void {
  failed.value = false;
  attempt.value += 1;
}

function loaded(): void {
  if (video.value) video.value.playbackRate = rate.value;
}
</script>

<template>
  <div
    class="overflow-hidden rounded-lg border border-surface-200 dark:border-surface-700"
  >
    <div class="bg-black">
      <div
        v-if="failed"
        role="alert"
        class="flex flex-col items-center gap-3 px-6 py-10 text-center text-sm text-surface-200"
      >
        <p>This recording could not be loaded.</p>
        <Button size="small" severity="secondary" @click="retry">
          <AppIcon :icon="{ type: 'lucide', value: 'refresh-cw' }" :size="14" />
          Retry
        </Button>
      </div>
      <video
        v-else
        :key="attempt"
        ref="video"
        :src="src"
        controls
        preload="metadata"
        class="h-auto w-full"
        @loadedmetadata="loaded"
        @error="failed = true"
      >
        Your browser cannot play this recording.
      </video>
    </div>
    <PlayerBar
      v-model:rate="rate"
      :download-href="downloadSrc"
      :download-name="downloadName"
    />
  </div>
</template>
