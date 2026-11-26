import { useEffect, useRef, useState } from "react";
import { useQuery } from "@tanstack/react-query";
import { RotateCcw } from "lucide-react";
import { openPrevis } from "../previs/api";
import { readProjectModel } from "../previs/projectModels";
import { orbitPreview, type PreviewView } from "./scriptPreviewCamera";
import { apiErrorMessage } from "@platform/api/errors";

export default function ScriptScene3DPreview({
  project,
  id,
}: {
  project: string;
  id: string;
}) {
  const root = useRef<HTMLDivElement>(null);
  const navigation = useRef<HTMLDivElement>(null);
  const [reset, setReset] = useState(0);
  const [error, setError] = useState("");
  const [ready, setReady] = useState(false);
  const scene = useQuery({
    queryKey: ["visual-script-stage-preview", project, id],
    queryFn: ({ signal }) => openPrevis(project, id, signal),
  });
  useEffect(() => {
    if (!root.current || !scene.data) return;
    let disposed = false;
    let host:
      | ReturnType<
          (typeof import("../../../../vendor/toonflow/trumanHost"))["mountTrumanMap"]
        >
      | undefined;
    let document: Record<string, unknown>;
    let props: import("../../../../vendor/toonflow/trumanHost").TrumanHostProps;
    let frame = 0;
    let drag: { id: number; x: number; y: number } | undefined;
    const surface = navigation.current!;
    const navigate = (dx: number, dy: number, zoom = 0) => {
      if (!host) return;
      const view = document.view as PreviewView;
      document = { ...document, view: orbitPreview(view, dx, dy, zoom) };
      if (!frame)
        frame = requestAnimationFrame(() => {
          frame = 0;
          if (!disposed) host?.update({ ...props, document });
        });
    };
    const down = (e: PointerEvent) => {
      if (e.button !== 0) return;
      e.preventDefault();
      surface.focus();
      surface.setPointerCapture(e.pointerId);
      drag = { id: e.pointerId, x: e.clientX, y: e.clientY };
    };
    const move = (e: PointerEvent) => {
      if (!drag || drag.id !== e.pointerId) return;
      navigate(e.clientX - drag.x, e.clientY - drag.y);
      drag = { id: e.pointerId, x: e.clientX, y: e.clientY };
    };
    const up = () => {
      drag = undefined;
    };
    const wheel = (e: WheelEvent) => {
      e.preventDefault();
      navigate(0, 0, e.deltaY * 0.001);
    };
    const key = (e: KeyboardEvent) => {
      const actions: Record<string, number[]> = {
        ArrowLeft: [-12, 0],
        ArrowRight: [12, 0],
        ArrowUp: [0, -12],
        ArrowDown: [0, 12],
        "+": [0, 0, -0.15],
        "=": [0, 0, -0.15],
        "-": [0, 0, 0.15],
      };
      const values = actions[e.key];
      if (values) {
        e.preventDefault();
        navigate(values[0], values[1], values[2] ?? 0);
      }
    };
    surface.addEventListener("pointerdown", down);
    surface.addEventListener("pointermove", move);
    surface.addEventListener("pointerup", up);
    surface.addEventListener("pointercancel", up);
    surface.addEventListener("lostpointercapture", up);
    surface.addEventListener("wheel", wheel, { passive: false });
    surface.addEventListener("keydown", key);
    setReady(false);
    setError("");
    import("../../../../vendor/toonflow/trumanHost")
      .then(({ mountTrumanMap, validateScene }) => {
        if (disposed || !root.current) return;
        document = validateScene(structuredClone(scene.data.document));
        props = {
          document,
          interactionLocked: true,
          readOnly: true,
          saving: false,
          error: "",
          statusMessage: "",
          loadProjectModel: (path) => readProjectModel(project, path),
          onChange() {},
          onSave() {},
          onClose() {},
        };
        host = mountTrumanMap(root.current, props);
        const canvas = root.current.querySelector("canvas");
        if (canvas) {
          canvas.tabIndex = -1;
          canvas.setAttribute("aria-hidden", "true");
        }
        setReady(true);
      })
      .catch((failure) => {
        if (!disposed) setError(apiErrorMessage(failure));
      });
    return () => {
      disposed = true;
      cancelAnimationFrame(frame);
      surface.removeEventListener("pointerdown", down);
      surface.removeEventListener("pointermove", move);
      surface.removeEventListener("pointerup", up);
      surface.removeEventListener("pointercancel", up);
      surface.removeEventListener("lostpointercapture", up);
      surface.removeEventListener("wheel", wheel);
      surface.removeEventListener("keydown", key);
      host?.dispose();
    };
  }, [scene.data, project, reset]);
  return (
    <div className="script-3d-preview">
      <div className="script-3d-host" ref={root} />
      <div
        className="script-3d-navigation"
        ref={navigation}
        role="img"
        tabIndex={0}
        aria-label="只读三维场景：拖动旋转，滚轮缩放，方向键旋转，加减键缩放"
      />
      {(scene.isPending || !ready) && !error && !scene.isError && (
        <span className="script-preview-status">加载三维场景…</span>
      )}
      {(error || scene.isError) && (
        <span className="script-preview-status" role="alert">
          {error || "三维场景不可用或无权访问"}
          <button
            onClick={() => {
              void scene.refetch();
              setReset((n) => n + 1);
            }}
          >
            重试
          </button>
        </span>
      )}
      <button
        className="script-preview-reset"
        aria-label="复位三维视图"
        onClick={() => setReset((n) => n + 1)}
      >
        <RotateCcw size={14} />
      </button>
    </div>
  );
}
