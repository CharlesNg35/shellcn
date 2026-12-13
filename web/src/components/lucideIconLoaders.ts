import type { Component } from "vue";

// One lazy chunk per Lucide icon. The map of ~2000 chunk loaders is itself a
// lazy module, so it stays off the initial load until a non-core icon is named.
export const iconModules = import.meta.glob<Component>("./*.mjs", {
  base: "/node_modules/@lucide/vue/dist/esm/icons/",
  import: "default",
});
