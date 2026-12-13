<script setup lang="ts">
import AppAlert from "../../components/AppAlert.vue";
import type { PluginLoadFailure } from "../../types/projection";

defineProps<{ failures: PluginLoadFailure[] }>();
</script>

<template>
  <ul
    v-if="failures.length"
    class="flex flex-col gap-2"
    aria-label="Plugins that failed to load"
  >
    <li v-for="failure in failures" :key="failure.file">
      <AppAlert tone="warning" :title="`${failure.file} was not loaded`">
        <p class="first-letter:uppercase">{{ failure.error }}</p>
      </AppAlert>
    </li>
  </ul>
</template>
