import { createSharedComposable, useMediaQuery } from "@vueuse/core";

// Short viewports (a laptop at 200% zoom, a phone in landscape) have little
// height; the workspace chrome compresses there so data rows stay visible.
export const SHORT_VIEWPORT_QUERY = "(max-height: 640px)";

export const useShortViewport = createSharedComposable(() =>
  useMediaQuery(SHORT_VIEWPORT_QUERY),
);
