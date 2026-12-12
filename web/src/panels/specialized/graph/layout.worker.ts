import { layoutGraph } from "./layout";
import type { LayoutJob } from "./layoutRunner";

self.onmessage = (event: MessageEvent<LayoutJob>) => {
  const { nodes, edges, mode, aspect } = event.data;
  const positions = layoutGraph(nodes, edges, mode, aspect);
  self.postMessage([...positions]);
};
