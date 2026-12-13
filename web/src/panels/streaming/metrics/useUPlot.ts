import { onBeforeUnmount, watch, type Ref } from "vue";
import { useResizeObserver } from "@vueuse/core";
import uPlot from "uplot";
import "uplot/dist/uPlot.min.css";

// Owns one uPlot instance in `host`: built when the host has a size, rebuilt
// when `options` change (series set, theme), fed with setData otherwise and
// destroyed with the component so no canvas or listener outlives it.
export function useUPlot(
  host: Ref<HTMLElement | null>,
  options: () => Omit<uPlot.Options, "width" | "height">,
  data: () => uPlot.AlignedData,
  height: () => number,
) {
  let plot: uPlot | null = null;

  function size(): { width: number; height: number } | null {
    const width = host.value?.clientWidth ?? 0;
    return width > 0 ? { width, height: height() } : null;
  }

  function destroy(): void {
    plot?.destroy();
    plot = null;
  }

  function build(): void {
    destroy();
    const box = size();
    if (!host.value || !box) return;
    try {
      plot = new uPlot({ ...options(), ...box }, data(), host.value);
    } catch {
      plot = null; // test env without a canvas backend
    }
  }

  watch(options, build);
  watch(data, (next) => {
    if (plot) plot.setData(next);
    else build();
  });
  watch(host, build, { flush: "post" });
  useResizeObserver(host, () => {
    const box = size();
    if (!box) return;
    if (!plot) build();
    else if (box.width !== plot.width || box.height !== plot.height)
      plot.setSize(box);
  });
  onBeforeUnmount(destroy);

  return { plot: () => plot };
}
