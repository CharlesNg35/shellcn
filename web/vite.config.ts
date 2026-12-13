import { defineConfig, loadEnv } from "vite";
import vue from "@vitejs/plugin-vue";
import tailwindcss from "@tailwindcss/vite";
import { fileURLToPath, URL } from "node:url";
import { mockApiPlugin } from "./mock/server.ts";

// https://vite.dev/config/
export default defineConfig(({ mode }) => {
  const env = loadEnv(mode, process.cwd(), "");
  const useMock = env.VITE_API === "mock";

  return {
    base: "/",
    plugins: [vue(), tailwindcss(), ...(useMock ? [mockApiPlugin()] : [])],
    resolve: {
      alias: {
        "@": fileURLToPath(new URL("./src", import.meta.url)),
      },
    },
    // Pre-bundle the full Lucide set so dev never re-optimizes (and reloads) when a
    // lazily-loaded panel first pulls an icon.
    optimizeDeps: {
      include: ["@lucide/vue"],
    },
    build: {
      outDir: "dist",
      modulePreload: {
        // An icon chunk only depends on the core icon chunk, which is loaded
        // already; listing it for every icon would bloat the loader map.
        resolveDependencies: (_file, deps, { hostId }) =>
          hostId.includes("lucideIconLoaders") ? [] : deps,
      },
      rolldownOptions: {
        output: {
          codeSplitting: {
            groups: [
              // Icons the core imports statically are also reachable through
              // their own lazy entry; keep them in one chunk instead of one
              // preloaded file each, and leave the rest as per-icon chunks.
              {
                name: "lucide-core",
                test: /[\\/]@lucide[\\/]vue[\\/]dist[\\/]esm[\\/]icons[\\/]/,
                minShareCount: 2,
              },
            ],
          },
        },
      },
    },
    server: useMock
      ? {}
      : {
          proxy: {
            "/api": {
              target: env.VITE_API_TARGET || "http://localhost:8081",
              changeOrigin: false,
              ws: true,
            },
          },
        },
  };
});
