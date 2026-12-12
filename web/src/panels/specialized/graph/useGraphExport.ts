import { nextTick, ref, type Ref } from "vue";
import {
  getRectOfNodes,
  type GraphNode as FlowGraphNode,
} from "@vue-flow/core";
import { toJpeg, toPng, toSvg } from "html-to-image";

export type GraphExportFormat = "png" | "jpeg" | "svg";

const PADDING = 32;
// Browsers refuse canvases past ~16k px per side; leave room for pixelRatio.
const MAX_SIDE = 8000;
const SETTLE_TIMEOUT_MS = 2000;

interface Options {
  frame: Ref<HTMLElement | null>;
  nodes: () => FlowGraphNode[];
  renderAll: Ref<boolean>;
  fileName: (format: GraphExportFormat) => string;
  onSuccess: (fileName: string) => void;
  onError: (message: string) => void;
}

function frames(count: number): Promise<void> {
  return new Promise((resolve) => {
    const step = (left: number) =>
      left <= 0 ? resolve() : requestAnimationFrame(() => step(left - 1));
    step(count);
  });
}

async function settle(nodes: () => FlowGraphNode[]): Promise<void> {
  const deadline = performance.now() + SETTLE_TIMEOUT_MS;
  await nextTick();
  await frames(2);
  while (
    performance.now() < deadline &&
    nodes().some((n) => !n.dimensions.width || !n.dimensions.height)
  ) {
    await frames(1);
  }
}

function background(el: HTMLElement): string {
  const color = getComputedStyle(el).backgroundColor;
  return color && color !== "rgba(0, 0, 0, 0)" ? color : "#ffffff";
}

function keep(node: Node): boolean {
  if (!(node instanceof Element)) return true;
  return !node.closest(".vue-flow__controls, .vue-flow__minimap");
}

function download(dataUrl: string, filename: string): void {
  const link = document.createElement("a");
  link.href = dataUrl;
  link.download = filename;
  link.rel = "noopener";
  link.click();
}

// Captures every node, not just the viewport: off-screen nodes are mounted for
// the capture and the pane is re-transformed to frame the whole graph.
export function useGraphExport(options: Options) {
  const exporting = ref(false);

  async function exportGraph(format: GraphExportFormat): Promise<void> {
    const root = options.frame.value?.querySelector<HTMLElement>(".vue-flow");
    const pane = root?.querySelector<HTMLElement>(
      ".vue-flow__transformationpane",
    );
    if (!root || exporting.value) return;
    exporting.value = true;
    options.renderAll.value = true;
    try {
      await settle(options.nodes);
      const target = pane ?? root;
      const bounds = getRectOfNodes(options.nodes());
      const scale = Math.min(
        1,
        MAX_SIDE / Math.max(bounds.width + PADDING * 2, 1),
        MAX_SIDE / Math.max(bounds.height + PADDING * 2, 1),
      );
      const width = Math.ceil((bounds.width + PADDING * 2) * scale);
      const height = Math.ceil((bounds.height + PADDING * 2) * scale);
      const x = (PADDING - bounds.x) * scale;
      const y = (PADDING - bounds.y) * scale;
      const settings = {
        backgroundColor: background(root),
        cacheBust: true,
        filter: keep,
        pixelRatio: Math.max(width, height) * 2 <= MAX_SIDE ? 2 : 1,
        ...(pane
          ? {
              width,
              height,
              style: {
                width: `${width}px`,
                height: `${height}px`,
                transform: `translate(${x}px, ${y}px) scale(${scale})`,
              },
            }
          : {}),
      };
      const dataUrl =
        format === "svg"
          ? await toSvg(target, settings)
          : format === "jpeg"
            ? await toJpeg(target, { ...settings, quality: 0.95 })
            : await toPng(target, settings);
      const name = options.fileName(format);
      download(dataUrl, name);
      options.onSuccess(name);
    } catch (e) {
      options.onError((e as Error).message);
    } finally {
      options.renderAll.value = false;
      exporting.value = false;
    }
  }

  return { exporting, exportGraph };
}
