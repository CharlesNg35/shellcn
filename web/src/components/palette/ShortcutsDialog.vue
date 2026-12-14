<script setup lang="ts">
import { computed } from "vue";
import Dialog from "primevue/dialog";
import { dialogRoot, dialogScrollRegion } from "@/primevue/preset";
import { SHORTCUTS, shortcutKeys } from "@/composables/keymap";

const paletteEscape = shortcutKeys().paletteAnywhere;

const visible = defineModel<boolean>("visible", { required: true });

const sections = computed(() => {
  const out = new Map<string, typeof SHORTCUTS>();
  for (const s of SHORTCUTS) {
    out.set(s.section, [...(out.get(s.section) ?? []), s]);
  }
  return [...out.entries()];
});
</script>

<template>
  <Dialog
    v-model:visible="visible"
    modal
    header="Keyboard shortcuts"
    dismissable-mask
    :pt="{
      root: dialogRoot('max-w-lg'),
      content: dialogScrollRegion('Shortcut list'),
    }"
  >
    <div class="flex flex-col gap-5" data-test="shortcuts-dialog">
      <section v-for="[title, list] in sections" :key="title">
        <h3
          class="mb-2 text-xs font-semibold tracking-wide text-muted-color uppercase"
        >
          {{ title }}
        </h3>
        <dl class="divide-y divide-surface-100 dark:divide-surface-800">
          <div
            v-for="s in list"
            :key="s.label"
            class="flex items-center justify-between gap-4 py-1.5 text-sm"
          >
            <dt class="text-surface-700 dark:text-surface-200">
              {{ s.label }}
            </dt>
            <dd class="flex shrink-0 items-center gap-1">
              <template v-for="(k, i) in s.keys" :key="k">
                <span v-if="i" class="text-xs text-muted-color">or</span>
                <kbd
                  class="rounded border border-surface-300 bg-surface-50 px-1.5 py-0.5 font-mono text-[11px] text-surface-600 dark:border-surface-700 dark:bg-surface-900 dark:text-surface-300"
                  >{{ k }}</kbd
                >
              </template>
            </dd>
          </div>
        </dl>
      </section>
      <p class="text-xs text-muted-color">
        Terminals, editors and remote desktops keep every other key while they
        have focus; {{ paletteEscape }} still opens the palette from them.
      </p>
    </div>
  </Dialog>
</template>
