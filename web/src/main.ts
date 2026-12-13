import { createApp } from "vue";
import { createPinia } from "pinia";
import PrimeVue from "primevue/config";
import ToastService from "primevue/toastservice";
import ConfirmationService from "primevue/confirmationservice";
import { KeyboardTooltip } from "./primevue/keyboardTooltip";
import { OverlayEscape } from "./primevue/overlayEscape";
import App from "./App.vue";
import router from "./router";
import { primeVuePassthrough } from "./primevue/preset";
import { useTheme } from "./composables/useTheme";
import { useDensityAttribute } from "./stores/preferences";
import { handleChunkError, installChunkErrorHandling } from "./lib/chunkErrors";
import "./style.css";

// Apply the stored/system theme app-wide before first paint so every route
// (including login) renders in the right scheme with no flash.
useTheme();
useDensityAttribute();

// A chunk that fails to download, on boot or later, shows an error with a
// retry instead of leaving the loader up for good.
installChunkErrorHandling(router);
void router.isReady().catch(handleChunkError);

createApp(App)
  .use(createPinia())
  .use(router)
  .use(PrimeVue, { unstyled: true, pt: primeVuePassthrough })
  .use(ToastService)
  .use(ConfirmationService)
  .use(OverlayEscape)
  .directive("tooltip", KeyboardTooltip)
  .mount("#app");
