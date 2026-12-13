<script setup lang="ts">
import { computed, ref, useId } from "vue";
import { useRouter } from "vue-router";
import Button from "primevue/button";
import { useResizeObserver } from "@vueuse/core";
import AppIcon from "../AppIcon.vue";
import { useAuthStore } from "../../stores/auth";
import { useConnectionsStore } from "../../stores/connections";
import { useConnectionDialogsStore } from "../../stores/connectionDialogs";
import { fullRowCount, quickStartPlugins } from "./quickStart";

const QUICK_START = 8;

const auth = useAuthStore();
const conns = useConnectionsStore();
const dialogs = useConnectionDialogsStore();
const router = useRouter();
const headingId = useId();
const quickId = useId();

const grid = ref<HTMLElement | null>(null);
const columns = ref(0);

// The grid auto-fills its width, so the resolved track list is the column
// count the tiles actually get at this size.
useResizeObserver(grid, () => {
  if (!grid.value) return;
  columns.value = getComputedStyle(grid.value)
    .gridTemplateColumns.split(" ")
    .filter(Boolean).length;
});

const quick = computed(() =>
  quickStartPlugins(
    conns.plugins,
    fullRowCount(conns.plugins.length, columns.value, QUICK_START),
  ),
);
const more = computed(() => conns.plugins.length - quick.value.length);

function browseProtocols(): void {
  void router.push({ name: "protocols" });
}
</script>

<template>
  <section
    :aria-labelledby="headingId"
    class="flex flex-col gap-8 rounded-xl border border-surface-200 bg-surface-0 px-6 py-10 sm:px-10 dark:border-surface-800 dark:bg-surface-950"
    data-test="home-empty"
  >
    <div class="flex flex-col items-center gap-3 text-center">
      <span
        class="flex h-12 w-12 items-center justify-center rounded-xl bg-primary-50 text-primary-600 dark:bg-primary-950/40 dark:text-primary-300"
      >
        <AppIcon :icon="{ type: 'lucide', value: 'plug-zap' }" :size="24" />
      </span>
      <h2
        :id="headingId"
        class="text-xl font-semibold tracking-tight text-surface-900 dark:text-surface-0"
      >
        {{
          auth.canCreate
            ? "Create your first connection"
            : "No connections shared with you yet"
        }}
      </h2>
      <p class="max-w-lg text-sm text-muted-color">
        <template v-if="auth.canCreate">
          A connection holds the address and credentials for one server,
          database, cluster or desktop. Sessions through it are brokered,
          permission-checked and audited.
        </template>
        <template v-else>
          Ask an administrator to share a connection with you. It will appear
          here and in the sidebar.
        </template>
      </p>
      <div
        v-if="auth.canCreate"
        class="mt-2 flex flex-wrap justify-center gap-2"
      >
        <Button data-test="home-empty-create" @click="dialogs.openCreate()">
          <AppIcon :icon="{ type: 'lucide', value: 'plus' }" :size="15" />
          New connection
        </Button>
        <Button
          v-if="auth.isAdmin"
          severity="secondary"
          variant="outlined"
          @click="browseProtocols"
        >
          <AppIcon :icon="{ type: 'lucide', value: 'blocks' }" :size="15" />
          Manage protocols
        </Button>
      </div>
    </div>

    <div
      v-if="auth.canCreate && quick.length"
      class="flex flex-col gap-3 border-t border-surface-200 pt-6 dark:border-surface-800"
    >
      <h3
        :id="quickId"
        class="text-xs font-semibold tracking-wide text-muted-color uppercase"
      >
        Start with a protocol
      </h3>
      <ul
        ref="grid"
        :aria-labelledby="quickId"
        class="grid grid-cols-[repeat(auto-fill,minmax(13rem,1fr))] gap-2"
      >
        <li v-for="p in quick" :key="p.name">
          <Button
            severity="secondary"
            variant="outlined"
            class="w-full justify-start gap-3 text-left"
            :aria-label="`New ${p.title} connection`"
            @click="dialogs.openCreate(p.name)"
          >
            <span
              class="flex h-8 w-8 shrink-0 items-center justify-center rounded-md bg-surface-100 text-surface-600 dark:bg-surface-800 dark:text-surface-200"
            >
              <AppIcon :icon="p.icon" :size="16" />
            </span>
            <span class="flex min-w-0 flex-col">
              <span class="truncate text-sm font-medium">{{ p.title }}</span>
              <span class="truncate text-xs font-normal text-muted-color">{{
                p.category.label
              }}</span>
            </span>
          </Button>
        </li>
      </ul>
      <Button
        v-if="more > 0"
        variant="link"
        size="small"
        class="self-start"
        @click="dialogs.openCreate()"
      >
        Browse all {{ conns.plugins.length }} protocols
      </Button>
    </div>
  </section>
</template>
