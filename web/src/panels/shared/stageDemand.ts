import { reactive } from "vue";

export type StageName = "wasm" | "webProxy";

// The app mounts a persistent iframe stage only once a panel that uses it
// opens, so neither stage is part of the first paint. A stage stays mounted
// after that, keeping its iframes alive across panel moves.
export const stagesWanted = reactive<Record<StageName, boolean>>({
  wasm: false,
  webProxy: false,
});
