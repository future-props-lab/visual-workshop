// @vitest-environment jsdom
import { act, useState } from "react";
import { createRoot } from "react-dom/client";
import { afterEach, expect, it, vi } from "vitest";
import { useCanvasSpatialActions } from "../src/features/visual-workshop/canvas/useCanvasSpatialActions";
import type { VisualCanvasNode } from "../src/features/visual-workshop/api";
import type { Viewport } from "../src/features/visual-workshop/canvas/geometry";

const rect = (left: number, top: number, width: number, height: number) => ({ left, top, right: left + width, bottom: top + height, x: left, y: top, width, height, toJSON() {} });
afterEach(() => { document.body.innerHTML = ""; vi.restoreAllMocks(); vi.unstubAllGlobals(); });
it("reveals an attached editor beside an edge node at large zoom without changing the graph", async () => {
  vi.stubGlobal("IS_REACT_ACT_ENVIRONMENT", true);
  const host = document.createElement("div"), surface = document.createElement("div"), card = document.createElement("article"), panel = document.createElement("aside"), controls = document.createElement("div"), react = document.createElement("div");
  document.body.append(host, react); host.append(surface, card, controls); card.append(panel);
  card.dataset.nodeId = "edge"; panel.className = "canvas-node-inspector"; panel.style.position = "absolute"; controls.className = "canvas-controls";
  surface.getBoundingClientRect = () => rect(0, 0, 1000, 700);
  panel.getBoundingClientRect = () => rect(780, 536, 760, 340);
  controls.getBoundingClientRect = () => rect(300, 640, 400, 40);
  const node = { id: "edge", kind: "video", position: { x: 1000, y: 300 } } as VisualCanvasNode;
  let viewport: Viewport = { x: 0, y: 0, zoom: 2 }, actions: ReturnType<typeof useCanvasSpatialActions>;
  function Harness() {
    const [value, setValue] = useState(viewport); viewport = value;
    actions = useCanvasSpatialActions({ surface: { current: surface }, viewport: value, setViewport: setValue, nodesRef: { current: [node] }, edgesRef: { current: [] }, commitSnapshot: vi.fn(), conflictRef: { current: false }, interactionActive: false, selectedNodeIds: [node.id], setSaveMessage: vi.fn() });
    return null;
  }
  const root = createRoot(react);
  await act(async () => root.render(<Harness />));
  await act(async () => actions!.revealNodes([node], { includeEditor: true }));
  expect(780 + viewport.x).toBeGreaterThanOrEqual(16);
  expect(780 + viewport.x + 760).toBeLessThanOrEqual(984);
  expect(536 + viewport.y).toBeGreaterThanOrEqual(16);
  expect(536 + viewport.y + 340).toBeLessThanOrEqual(624);
  expect(viewport.zoom).toBe(2);
  expect(node.position).toEqual({ x: 1000, y: 300 });
  await act(async () => root.unmount());
});
