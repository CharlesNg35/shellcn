import { describe, expect, it } from "vitest";
import { effectScope, nextTick, ref } from "vue";
import type { Edge } from "@xyflow/vue";
import { useGraphHighlight } from "./useGraphHighlight";

describe("useGraphHighlight", () => {
  it("dims unrelated nodes by their box, never by fading their labels", async () => {
    const edges = ref<Edge[]>([
      { id: "e1", source: "a", target: "b", data: { label: "fk" } },
    ]);
    const scope = effectScope();
    scope.run(() =>
      useGraphHighlight("g", edges, ref(new Set<string>()), ref("a")),
    );
    await nextTick();
    const css = [...document.head.querySelectorAll("style")]
      .map((s) => s.textContent ?? "")
      .join("\n");
    scope.stop();

    const nodeRules = css
      .split("\n")
      .filter((rule) => rule.includes(".vue-flow__node:not("));
    expect(nodeRules.length).toBeGreaterThan(0);
    expect(nodeRules.join("\n")).not.toMatch(/opacity/);
    expect(nodeRules.join("\n")).toContain("var(--p-text-muted-color)");
    expect(
      nodeRules.some((rule) =>
        /\.vue-flow__node:not\([^)]*\)\.shellcn-graph-node \{[^}]*border-color: transparent/.test(
          rule,
        ),
      ),
      "a plain node, which has no record box, is dimmed too",
    ).toBe(true);
    expect(css).toMatch(/\.vue-flow__edge:not\([^)]*\) \{ opacity: 0\.12; \}/);
  });
});
