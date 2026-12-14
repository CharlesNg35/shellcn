<script setup lang="ts">
import { defineAsyncComponent, onMounted, onUnmounted, ref, watch } from "vue";
import { RouterView, useRouter } from "vue-router";
import { useToast } from "primevue/usetoast";
import type { ToastMessageOptions } from "primevue/toast";
import ConfirmDialog from "primevue/confirmdialog";
import { setApiErrorHandler, type ApiError } from "./api/client";
import { useAuthStore } from "./stores/auth";
import { clearStoredScope, useScopeStore } from "./stores/scope";
import { purgeUserStorage } from "./lib/userStorage";
import AppToast from "./components/AppToast.vue";
import { bulkResult } from "./panels/shared/bulkResult";
import { setConfirmationHandler } from "./api/dataSource";
import {
  askForConfirmation,
  pendingConfirmation,
} from "./panels/shared/heldConfirmation";
import { showOnceResult } from "./panels/shared/showOnceState";
import AppIcon from "./components/AppIcon.vue";
import AppRouteLoader from "./components/AppRouteLoader.vue";
import ChunkLoadError from "./components/ChunkLoadError.vue";
import { chunkError } from "./lib/chunkErrors";
import { stagesWanted } from "./panels/shared/stageDemand";
import { encodeRedirectTarget } from "./router/redirect";

// The bulk result table loads only once a run has results to show.
const WasmStage = defineAsyncComponent(
  () => import("./panels/wasm/WasmStage.vue"),
);
const WebProxyStage = defineAsyncComponent(
  () => import("./panels/web/WebProxyStage.vue"),
);
const BulkResultDialog = defineAsyncComponent(
  () => import("./panels/shared/BulkResultDialog.vue"),
);
const HeldConfirmationDialog = defineAsyncComponent(
  () => import("./panels/shared/HeldConfirmationDialog.vue"),
);
const ShowOnceDialog = defineAsyncComponent(
  () => import("./panels/shared/ShowOnceDialog.vue"),
);

const toast = useToast();
const router = useRouter();
const auth = useAuthStore();
const routeLoading = ref(false);
let routeLoadingTimer: ReturnType<typeof window.setTimeout> | undefined;
let removeBeforeGuard: (() => void) | undefined;
let removeAfterGuard: (() => void) | undefined;
let removeErrorGuard: (() => void) | undefined;
const API_ERROR_TOAST_DEDUPE_MS = 10_000;
const shownApiErrorToasts = new Map<string, number>();
let apiErrorToasts: ToastMessageOptions[] = [];

// A failure under the previous scope says nothing about the new one.
const scope = useScopeStore();
watch(
  () => JSON.stringify(scope.byConnection),
  () => {
    for (const message of apiErrorToasts) toast.remove(message);
    apiErrorToasts = [];
    shownApiErrorToasts.clear();
  },
);

function stopRouteLoading(): void {
  if (routeLoadingTimer) {
    window.clearTimeout(routeLoadingTimer);
    routeLoadingTimer = undefined;
  }
  routeLoading.value = false;
}

// A refused scope (a context without access) fails several requests at once,
// often in interleaved repeats: each distinct failure shows once per window.
function shouldShowApiErrorToast(err: ApiError): boolean {
  const now = Date.now();
  for (const [key, shownAt] of shownApiErrorToasts) {
    if (now - shownAt >= API_ERROR_TOAST_DEDUPE_MS)
      shownApiErrorToasts.delete(key);
  }
  const key = `${err.status}:${err.message}`;
  if (shownApiErrorToasts.has(key)) return false;
  shownApiErrorToasts.set(key, now);
  return true;
}

function toLogin(): void {
  if (router.currentRoute.value.name === "login") return;
  auth.clear();
  clearStoredScope();
  purgeUserStorage();
  void router.push({
    name: "login",
    query: {
      redirect: encodeRedirectTarget(router.currentRoute.value.fullPath),
    },
  });
}

// A stream that ended with its browser session sends the user to sign in at
// once, before a request has to fail for it.
watch(
  () => auth.signInNotice,
  (notice) => {
    if (notice && auth.isAuthenticated) toLogin();
  },
);

// 401 → re-login; 403/network/server errors → toast. 400/404/409 pass through
// to the caller for inline handling so feedback isn't duplicated.
onMounted(() => {
  shownApiErrorToasts.clear();
  removeBeforeGuard = router.beforeEach((to, from) => {
    if (to.fullPath === from.fullPath) return;
    stopRouteLoading();
    routeLoadingTimer = window.setTimeout(() => {
      routeLoading.value = true;
    }, 120);
  });
  removeAfterGuard = router.afterEach(stopRouteLoading);
  removeErrorGuard = router.onError(stopRouteLoading);

  setConfirmationHandler(askForConfirmation);
  setApiErrorHandler((err: ApiError) => {
    // Until the session check settles, failures are the boot screen's to show.
    if (!auth.ready) return;
    if (err.status === 401 && err.authRequired) {
      // Only a session that expired sends the user to sign in. Signed out,
      // the router guard decides: an invitation link is public, and during
      // the first navigation currentRoute is still "/", not the link.
      if (!auth.isAuthenticated) return;
      toLogin();
      return;
    }
    // A connection that is gone has its own notice (useConnectionGone).
    if (err.goneConnectionId) return;
    // 503 is a transient/unavailable state (e.g. an offline agent) surfaced
    // inline by callers; toasting it would spam on every poll.
    if (
      err.status === 403 ||
      err.status === 0 ||
      (err.status >= 500 && err.status !== 503)
    ) {
      if (!shouldShowApiErrorToast(err)) return;
      const message = {
        severity: "error" as const,
        summary: err.status === 403 ? "Not allowed" : "Something went wrong",
        detail: err.message,
        life: 5000,
      };
      apiErrorToasts.push(message);
      toast.add(message);
    }
  });
});
onUnmounted(() => {
  setApiErrorHandler(null);
  setConfirmationHandler(null);
  shownApiErrorToasts.clear();
  removeBeforeGuard?.();
  removeAfterGuard?.();
  removeErrorGuard?.();
  stopRouteLoading();
});
</script>

<template>
  <!-- Session bootstrap gate: a branded loader covers the brief window between
       mount and the first route resolving (auth /me), so there's no blank flash
       or premature login flicker. Hands off seamlessly from the index.html splash. -->
  <AppRouteLoader v-if="!auth.ready" label="Loading ShellCN" :fixed="false" />
  <template v-else>
    <RouterView v-slot="{ Component }">
      <component :is="Component" />
    </RouterView>
    <Transition
      enter-active-class="transition-opacity duration-150"
      enter-from-class="opacity-0"
      enter-to-class="opacity-100"
      leave-active-class="transition-opacity duration-150"
      leave-from-class="opacity-100"
      leave-to-class="opacity-0"
    >
      <AppRouteLoader v-if="routeLoading" label="Loading view" />
    </Transition>
  </template>
  <ChunkLoadError
    v-if="chunkError || auth.unreachable"
    :reason="chunkError ? 'chunk' : 'server'"
  />
  <AppToast />
  <BulkResultDialog v-if="bulkResult" />
  <HeldConfirmationDialog v-if="pendingConfirmation" />
  <ShowOnceDialog v-if="showOnceResult" />
  <WasmStage v-if="stagesWanted.wasm" />
  <WebProxyStage v-if="stagesWanted.webProxy" />
  <ConfirmDialog>
    <template #message="{ message }">
      <div class="flex items-start gap-3">
        <AppIcon
          :icon="{
            type: 'lucide',
            value: message.icon === 'info' ? 'info' : 'triangle-alert',
          }"
          :size="20"
          class="mt-0.5 shrink-0"
          :class="
            message.icon === 'info' ? 'text-primary-500' : 'text-rose-500'
          "
        />
        <p class="text-sm text-surface-600 dark:text-surface-300">
          {{ message.message }}
        </p>
      </div>
    </template>
  </ConfirmDialog>
</template>
