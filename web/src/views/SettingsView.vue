<script setup lang="ts">
import { onMounted, ref } from "vue";
import Button from "primevue/button";
import InputNumber from "primevue/inputnumber";
import { useTheme } from "../composables/useTheme";
import { useAuthStore } from "../stores/auth";
import { adminSettingsApi } from "../api/admin";
import { useLiveBudgetStore } from "../stores/liveBudget";
import {
  MAX_LIVE_SESSION_BUDGET,
  MIN_LIVE_SESSION_BUDGET,
} from "../stores/sessionLimits";
import RoleGate from "../components/RoleGate.vue";
import AppIcon from "../components/AppIcon.vue";
import AppPage from "../components/AppPage.vue";
import VersionCard from "../components/VersionCard.vue";

const { isDark, toggle } = useTheme();
const auth = useAuthStore();
const liveBudget = useLiveBudgetStore();

const emailEnabled = ref<boolean | null>(null);

onMounted(async () => {
  if (!auth.isAdmin) return;
  try {
    emailEnabled.value = (await adminSettingsApi.emailStatus()).enabled;
  } catch {
    emailEnabled.value = null;
  }
});

const linkClass =
  "flex items-center gap-3 rounded-lg border border-surface-200 px-4 py-3 transition-colors hover:bg-surface-100 focus-visible:ring-2 focus-visible:ring-primary-500/35 focus-visible:outline-none dark:border-surface-800 dark:hover:bg-surface-800/60";
</script>

<template>
  <AppPage scroll>
    <h1 class="text-2xl font-semibold text-surface-900 dark:text-surface-0">
      Settings
    </h1>

    <div
      class="flex items-center gap-3 rounded-lg border border-surface-200 px-4 py-3 dark:border-surface-800"
    >
      <AppIcon
        :icon="{ type: 'lucide', value: 'palette' }"
        :size="18"
        class="text-surface-400"
      />
      <p
        class="min-w-0 flex-1 font-medium text-surface-800 dark:text-surface-100"
      >
        Appearance
      </p>
      <Button type="button" severity="secondary" outlined @click="toggle">
        {{ isDark ? "Dark" : "Light" }}
      </Button>
    </div>

    <div
      class="flex flex-wrap items-center gap-3 rounded-lg border border-surface-200 px-4 py-3 dark:border-surface-800"
    >
      <AppIcon
        :icon="{ type: 'lucide', value: 'activity' }"
        :size="18"
        class="text-surface-400"
      />
      <div class="min-w-0 flex-1">
        <label
          for="live-session-budget"
          class="font-medium text-surface-800 dark:text-surface-100"
        >
          Live sessions kept connected
        </label>
        <p
          id="live-session-budget-help"
          class="text-xs text-surface-500 dark:text-surface-400"
        >
          Hidden tabs stay connected up to this limit; beyond it the least
          recently used unpinned tab is disconnected. {{ liveBudget.count }}
          live now.
        </p>
      </div>
      <div class="w-36 shrink-0">
        <InputNumber
          v-model="liveBudget.limit"
          input-id="live-session-budget"
          :pt="{
            pcInputText: {
              root: { 'aria-describedby': 'live-session-budget-help' },
            },
          }"
          :pt-options="{ mergeProps: true }"
          :min="MIN_LIVE_SESSION_BUDGET"
          :max="MAX_LIVE_SESSION_BUDGET"
          :allow-empty="false"
          show-buttons
          button-layout="horizontal"
        >
          <template #incrementicon>
            <AppIcon :icon="{ type: 'lucide', value: 'plus' }" :size="14" />
          </template>
          <template #decrementicon>
            <AppIcon :icon="{ type: 'lucide', value: 'minus' }" :size="14" />
          </template>
        </InputNumber>
      </div>
    </div>

    <RouterLink :to="{ name: 'profile' }" :class="linkClass">
      <AppIcon
        :icon="{ type: 'lucide', value: 'user' }"
        :size="18"
        class="text-surface-400"
      />
      <span
        class="min-w-0 flex-1 font-medium text-surface-800 dark:text-surface-100"
      >
        My Profile
      </span>
      <AppIcon
        :icon="{ type: 'lucide', value: 'chevron-right' }"
        :size="16"
        class="text-surface-300"
      />
    </RouterLink>

    <RouterLink :to="{ name: 'activity' }" :class="linkClass">
      <AppIcon
        :icon="{ type: 'lucide', value: 'scroll-text' }"
        :size="18"
        class="text-surface-400"
      />
      <span
        class="min-w-0 flex-1 font-medium text-surface-800 dark:text-surface-100"
      >
        My activity
      </span>
      <AppIcon
        :icon="{ type: 'lucide', value: 'chevron-right' }"
        :size="16"
        class="text-surface-300"
      />
    </RouterLink>

    <RouterLink :to="{ name: 'ai-settings' }" :class="linkClass">
      <AppIcon
        :icon="{ type: 'lucide', value: 'sparkles' }"
        :size="18"
        class="text-surface-400"
      />
      <span
        class="min-w-0 flex-1 font-medium text-surface-800 dark:text-surface-100"
      >
        AI providers
      </span>
      <AppIcon
        :icon="{ type: 'lucide', value: 'chevron-right' }"
        :size="16"
        class="text-surface-300"
      />
    </RouterLink>

    <RoleGate admin>
      <RouterLink :to="{ name: 'users' }" :class="linkClass">
        <AppIcon
          :icon="{ type: 'lucide', value: 'users' }"
          :size="18"
          class="text-surface-400"
        />
        <span
          class="min-w-0 flex-1 font-medium text-surface-800 dark:text-surface-100"
        >
          Users &amp; access
        </span>
        <AppIcon
          :icon="{ type: 'lucide', value: 'chevron-right' }"
          :size="16"
          class="text-surface-300"
        />
      </RouterLink>

      <RouterLink :to="{ name: 'protocols' }" :class="linkClass">
        <AppIcon
          :icon="{ type: 'lucide', value: 'blocks' }"
          :size="18"
          class="text-surface-400"
        />
        <span
          class="min-w-0 flex-1 font-medium text-surface-800 dark:text-surface-100"
        >
          Protocols
        </span>
        <AppIcon
          :icon="{ type: 'lucide', value: 'chevron-right' }"
          :size="16"
          class="text-surface-300"
        />
      </RouterLink>

      <div
        class="flex items-center gap-3 rounded-lg border border-surface-200 px-4 py-3 dark:border-surface-800"
      >
        <AppIcon
          :icon="{ type: 'lucide', value: 'mail' }"
          :size="18"
          class="text-surface-400"
        />
        <p
          class="min-w-0 flex-1 font-medium text-surface-800 dark:text-surface-100"
        >
          Email
        </p>
        <span
          v-if="emailEnabled !== null"
          class="shrink-0 rounded-full px-2.5 py-1 text-xs font-medium"
          :class="
            emailEnabled
              ? 'bg-emerald-50 text-emerald-700 dark:bg-emerald-950/50 dark:text-emerald-300'
              : 'bg-surface-100 text-surface-600 dark:bg-surface-800 dark:text-surface-300'
          "
        >
          {{ emailEnabled ? "Configured" : "Not configured" }}
        </span>
      </div>
    </RoleGate>

    <VersionCard />
  </AppPage>
</template>
