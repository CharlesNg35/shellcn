import { ref } from "vue";
import { buildGraphSvg, type GraphSvg, type GraphSvgInput } from "./exportSvg";

export type GraphExportFormat = "png" | "jpeg" | "svg";

// Safari caps a canvas at ~16.7M pixels and every browser refuses very long
// sides; raster exports scale down to fit, SVG keeps full detail.
export const MAX_RASTER_PIXELS = 16_000_000;
export const MAX_RASTER_SIDE = 8192;
const RASTER_DENSITY = 2;

interface Options {
  input: () => GraphSvgInput;
  fileName: (format: GraphExportFormat) => string;
  onSuccess: (fileName: string, note?: string) => void;
  onError: (message: string) => void;
}

export function rasterScale(width: number, height: number): number {
  return Math.min(
    RASTER_DENSITY,
    Math.sqrt(MAX_RASTER_PIXELS / Math.max(width * height, 1)),
    MAX_RASTER_SIDE / Math.max(width, 1),
    MAX_RASTER_SIDE / Math.max(height, 1),
  );
}

async function rasterize(
  graph: GraphSvg,
  type: "image/png" | "image/jpeg",
  scale: number,
): Promise<Blob> {
  const url = URL.createObjectURL(
    new Blob([graph.svg], { type: "image/svg+xml" }),
  );
  try {
    const image = new Image();
    image.decoding = "async";
    image.src = url;
    await image.decode();
    const canvas = document.createElement("canvas");
    canvas.width = Math.max(1, Math.floor(graph.width * scale));
    canvas.height = Math.max(1, Math.floor(graph.height * scale));
    const ctx = canvas.getContext("2d");
    if (!ctx) throw new Error("Canvas is not available in this browser.");
    ctx.fillStyle = graph.background;
    ctx.fillRect(0, 0, canvas.width, canvas.height);
    ctx.drawImage(image, 0, 0, canvas.width, canvas.height);
    return await new Promise<Blob>((resolve, reject) =>
      canvas.toBlob(
        (blob) =>
          blob ? resolve(blob) : reject(new Error("Image encoding failed.")),
        type,
        0.92,
      ),
    );
  } finally {
    URL.revokeObjectURL(url);
  }
}

function download(blob: Blob, filename: string): void {
  const url = URL.createObjectURL(blob);
  const link = document.createElement("a");
  link.href = url;
  link.download = filename;
  link.rel = "noopener";
  link.click();
  setTimeout(() => URL.revokeObjectURL(url), 1000);
}

export function useGraphExport(options: Options) {
  const exporting = ref(false);

  async function exportGraph(format: GraphExportFormat): Promise<void> {
    if (exporting.value) return;
    exporting.value = true;
    try {
      const graph = buildGraphSvg(options.input());
      const name = options.fileName(format);
      if (format === "svg") {
        download(new Blob([graph.svg], { type: "image/svg+xml" }), name);
        options.onSuccess(name);
        return;
      }
      const scale = rasterScale(graph.width, graph.height);
      const blob = await rasterize(
        graph,
        format === "jpeg" ? "image/jpeg" : "image/png",
        scale,
      );
      download(blob, name);
      options.onSuccess(
        name,
        scale < 1
          ? `Scaled to ${Math.round(scale * 100)}% to fit the image size limit. Export SVG for full detail.`
          : undefined,
      );
    } catch (e) {
      options.onError((e as Error).message);
    } finally {
      exporting.value = false;
    }
  }

  return { exporting, exportGraph };
}
