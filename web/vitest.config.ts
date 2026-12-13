import { fileURLToPath } from "node:url";
import { mergeConfig, defineConfig } from "vitest/config";
import viteConfig from "./vite.config";

export default mergeConfig(
  viteConfig({ command: "serve", mode: "test" }),
  defineConfig({
    // Shared Go/TS test vectors live in the SDK, outside the web root.
    server: {
      fs: {
        allow: [
          fileURLToPath(new URL("./", import.meta.url)),
          fileURLToPath(new URL("../sdk/plugin/testdata", import.meta.url)),
        ],
      },
    },
    test: {
      environment: "jsdom",
      include: ["src/**/*.{test,spec}.ts", "e2e-live/**/*.test.ts"],
      exclude: ["e2e/**", "node_modules/**"],
      setupFiles: ["src/test/setup.ts"],
      // Theme tests read the design tokens from the stylesheet as text.
      css: { include: [/src\/style\.css/] },
      root: fileURLToPath(new URL("./", import.meta.url)),
    },
  }),
);
