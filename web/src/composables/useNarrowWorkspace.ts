import { createSharedComposable, useMediaQuery } from "@vueuse/core";

// Below this width a side-by-side split is too cramped: side panes fold into
// the bottom dock until the window widens again.
export const NARROW_WORKSPACE_QUERY = "(max-width: 1023.98px)";

export const useNarrowWorkspace = createSharedComposable(() =>
  useMediaQuery(NARROW_WORKSPACE_QUERY),
);
