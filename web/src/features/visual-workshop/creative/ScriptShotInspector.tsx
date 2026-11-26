import { lazy, Suspense, useState } from "react";
import { useQuery } from "@tanstack/react-query";
import { ArrowUpRight, ImageOff } from "lucide-react";
import { ImagePreview } from "@shared/ui/ImagePreview";
import { CustomSelect } from "@shared/ui/CustomSelect";
import type { VisualCanvasNode } from "../api";
import type { Shot } from "../storyboard/api";
import { nodeParameters } from "../storyboard/nodeParameters";
import type { Card, ScriptGroup } from "./api";
import { creationLinksKey, getCreationLinks } from "./creationLinks";
import { AssetChips } from "./ScriptAssets";
const Preview3D = lazy(() => import("./ScriptScene3DPreview"));

export function ScriptShotInspector({
  project,
  scene,
  groups,
  cards,
  nodes,
  productions,
  busy,
  readOnly,
  onMove,
  onEditScene,
  onOpenStage,
  onOpenNode,
}: {
  project: string;
  scene: ScriptGroup;
  groups: ScriptGroup[];
  cards: Card[];
  nodes: VisualCanvasNode[];
  productions: Shot[];
  busy: boolean;
  readOnly: boolean;
  onMove: (id: string) => void;
  onEditScene: () => void;
  onOpenStage?: (id: string) => void;
  onOpenNode?: (id: string) => void;
}) {
  const [mode, setMode] = useState("image");
  const links = useQuery({
    queryKey: creationLinksKey(project),
    queryFn: ({ signal }) => getCreationLinks(project, signal),
  });
  const card = cards.find((c) => c.id === scene.scene_card_id && !c.archived);
  const image = card?.adopted_asset_id;
  const stage = links.data?.scenes?.find(
    (binding) => binding.card_id === card?.id,
  )?.previs_scene_id;
  const show3d = !!stage && (!image || mode === "3d");
  return (
    <aside className="script-shot-inspector" aria-label="镜头属性">
      <h2>镜头属性</h2>
      <label className="inspector-label">所属场景</label>
      {!readOnly && groups.length > 1 ? (
        <div className="script-inspector-scene">
          <CustomSelect
            ariaLabel="移动镜头到场景"
            value={scene.id}
            disabled={busy}
            options={groups.map((g) => ({ value: g.id, label: g.title }))}
            onChange={(id) => {
              if (id !== scene.id) onMove(id);
            }}
          />
        </div>
      ) : (
        <button
          className="creative-quiet script-inspector-scene"
          disabled={busy}
          onClick={onEditScene}
        >
          {scene.title}
          <ArrowUpRight size={14} />
        </button>
      )}
      {image && stage && (
        <div
          className="script-preview-tabs"
          role="tablist"
          aria-label="场景预览类型"
        >
          <button
            role="tab"
            aria-selected={!show3d}
            onClick={() => setMode("image")}
          >
            图片
          </button>
          <button
            role="tab"
            aria-selected={show3d}
            onClick={() => setMode("3d")}
          >
            三维场景
          </button>
        </div>
      )}
      <div className="script-scene-preview">
        {show3d ? (
          <Suspense fallback={<span>加载三维预览…</span>}>
            <Preview3D key={stage} project={project} id={stage!} />
          </Suspense>
        ) : image ? (
          <ImagePreview
            src={`/v1/files/${image}/content`}
            alt={`${card.title} 场景参考图`}
            size={640}
          />
        ) : (
          <div className="script-preview-empty">
            <ImageOff size={25} />
            <span>
              {scene.scene_card_id ? "场景图片不可用" : "尚未绑定场景素材"}
            </span>
            <button
              className="creative-quiet"
              disabled={busy}
              onClick={onEditScene}
            >
              关联场景素材
            </button>
          </div>
        )}
      </div>
      {show3d && (
        <small className="script-preview-hint">拖动旋转 · 滚轮缩放</small>
      )}
      {links.isError && (
        <p role="alert" className="script-empty">
          三维关联读取失败
          <button onClick={() => void links.refetch()}>重试</button>
        </p>
      )}
      {stage && onOpenStage && (
        <button
          className="script-inline-link"
          disabled={busy}
          onClick={() => onOpenStage(stage)}
        >
          打开白模预演
          <ArrowUpRight size={13} />
        </button>
      )}
      <section className="script-generation-summary">
        <h3>生成节点参数</h3>
        {!productions.length && <p className="script-empty">未绑定生成节点</p>}
        {productions.map((shot) => {
          const { node, draft, label } = nodeParameters(shot, nodes);
          return (
            <div className="script-node-summary" key={shot.id}>
              <strong>{node?.title ?? shot.title}</strong>
              <p>
                {label}
                {draft ? ` · ${draft.resolution || "清晰度未设置"}` : ""}
              </p>
              {(shot.shot_size || shot.camera_motion) && (
                <small>
                  {[shot.shot_size, shot.camera_motion]
                    .filter(Boolean)
                    .join(" · ")}
                  （制作分镜）
                </small>
              )}
              {node && onOpenNode && (
                <button
                  className="script-inline-link"
                  disabled={busy}
                  onClick={() => onOpenNode(node.id)}
                >
                  打开生成节点
                  <ArrowUpRight size={13} />
                </button>
              )}
            </div>
          );
        })}
      </section>
      <section>
        <h3>角色</h3>
        <AssetChips
          ids={scene.character_card_ids ?? []}
          names={scene.characters}
          cards={cards}
        />
      </section>
      <section>
        <h3>道具</h3>
        <AssetChips
          ids={scene.prop_card_ids ?? []}
          names={scene.props}
          cards={cards}
        />
      </section>
      <button
        className="script-inline-link"
        disabled={busy}
        onClick={onEditScene}
      >
        查看完整场景
        <ArrowUpRight size={13} />
      </button>
    </aside>
  );
}
