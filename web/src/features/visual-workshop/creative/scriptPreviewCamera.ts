export type PreviewView = {
  position: { x: number; y: number; z: number };
  target: { x: number; y: number; z: number };
  fov?: number;
};
/** Navigation changes only the local view, never the saved scene content. */
export function orbitPreview(
  view: PreviewView,
  dx: number,
  dy: number,
  zoom = 0,
): PreviewView {
  const { position: p, target: t } = view;
  const x = p.x - t.x,
    y = p.y - t.y,
    z = p.z - t.z;
  const radius = Math.max(
    0.25,
    Math.min(
      5000,
      Math.hypot(x, y, z) * Math.exp(Math.max(-1, Math.min(1, zoom))),
    ),
  );
  const theta = Math.atan2(x, z) - dx * 0.008;
  const phi = Math.max(
    0.05,
    Math.min(Math.PI - 0.05, Math.atan2(Math.hypot(x, z), y) + dy * 0.008),
  );
  return {
    ...view,
    target: { ...t },
    position: {
      x: t.x + radius * Math.sin(phi) * Math.sin(theta),
      y: t.y + radius * Math.cos(phi),
      z: t.z + radius * Math.sin(phi) * Math.cos(theta),
    },
  };
}
