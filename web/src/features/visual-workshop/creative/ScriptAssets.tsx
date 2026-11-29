import { useState } from "react";
import { ImageOff, Plus, X } from "lucide-react";
import { ImagePreview } from "@shared/ui/ImagePreview";
import { CustomSelect } from "@shared/ui/CustomSelect";
import { DesignCardPicker } from "./DesignCardPicker";
import { SceneStageBinding } from "./SceneStageBinding";
import type { Card, CardKind, ScriptGroup } from "./api";

export function AssetChip({
  card,
  name,
  onRemove,
}: {
  card?: Card;
  name?: string;
  onRemove?: () => void;
}) {
  return (
    <span
      className={`script-asset-chip asset-${card?.kind ?? "unbound"}`}
      title={card?.archived ? "素材已归档" : card ? "" : "尚未绑定素材"}
    >
      {card?.adopted_asset_id && !card.archived ? (
        <ImagePreview
          src={`/v1/files/${card.adopted_asset_id}/thumbnail`}
          alt={card.title}
          size={320}
          interactive={false}
        />
      ) : (
        <span className="asset-missing">
          <ImageOff size={15} />
        </span>
      )}
      <span>{card?.title ?? name ?? "素材已不可用"}</span>
      {onRemove && (
        <button
          aria-label={`解除 ${card?.title ?? name} 关联`}
          onClick={onRemove}
        >
          <X size={12} />
        </button>
      )}
    </span>
  );
}
export function AssetChips({
  ids,
  names,
  cards,
  bindings = {},
}: {
  ids: string[];
  names?: string;
  cards: Card[];
  bindings?: Record<string, string>;
}) {
  const bound = ids.map((id) => cards.find((c) => c.id === id));
  const unbound = [
    ...new Set(
      (names ?? "")
        .split(/[、，,;；\n]/)
        .map((s) => s.trim())
        .filter(Boolean),
    ),
  ].filter((name) => !bindings[name] && !bound.some((c) => c?.title === name));
  return (
    <div className="script-asset-chips">
      {ids.map((id, i) => (
        <AssetChip key={id} card={bound[i]} name="素材已不可用" />
      ))}
      {unbound.map((name) => (
        <AssetChip key={name} name={name} />
      ))}
      {!ids.length && !unbound.length && (
        <small className="script-empty">尚未关联素材</small>
      )}
    </div>
  );
}
export function ScriptAssetBindings({
  project,
  scene,
  cards,
  busy,
  readOnly,
  onChange,
  onOpenStage,
}: {
  project: string;
  scene: ScriptGroup;
  cards: Card[];
  busy: boolean;
  readOnly: boolean;
  onChange: (patch: Partial<ScriptGroup>) => void;
  onOpenStage?: (id: string) => void;
}) {
  const [picking, setPicking] = useState<CardKind>();
  return (
    <section className="script-asset-bindings" aria-label="场景素材关联">
      <h3>场景素材</h3>
      <div className="script-binding-row">
        <span>场景</span>
        <CustomSelect
          ariaLabel="关联场景素材"
          value={scene.scene_card_id ?? ""}
          disabled={busy || readOnly}
          options={[
            { value: "", label: "未绑定场景素材" },
            ...cards
              .filter((c) => c.kind === "scene" && !c.archived)
              .map((c) => ({ value: c.id, label: c.title })),
            ...(scene.scene_card_id &&
            !cards.some((c) => c.id === scene.scene_card_id && !c.archived)
              ? [
                  {
                    value: scene.scene_card_id,
                    label: "原场景素材已不可用",
                    disabled: true,
                  },
                ]
              : []),
          ]}
          onChange={(id) => onChange({ scene_card_id: id || null })}
        />
      </div>
      {(["character", "prop"] as const).map((kind) => {
        const field =
          kind === "character" ? "character_card_ids" : "prop_card_ids";
        const ids = scene[field] ?? [];
        return (
          <div className="script-binding-row" key={kind}>
            <span>{kind === "character" ? "角色" : "道具"}</span>
            <div className="script-asset-chips">
              {ids.map((id) => (
                <AssetChip
                  key={id}
                  card={cards.find((c) => c.id === id)}
                  name="素材已不可用"
                  onRemove={
                    !readOnly && !busy
                      ? () => onChange({ [field]: ids.filter((v) => v !== id) })
                      : undefined
                  }
                />
              ))}
              {!readOnly && (
                <button
                  className="creative-quiet"
                  disabled={busy}
                  onClick={() => setPicking(kind)}
                >
                  <Plus size={13} />
                  关联素材
                </button>
              )}
            </div>
          </div>
        );
      })}
      {scene.scene_card_id && (
        <SceneStageBinding
          project={project}
          cardId={scene.scene_card_id}
          title={scene.title}
          readOnly={readOnly || busy}
          onOpen={onOpenStage}
        />
      )}
      {picking && (
        <DesignCardPicker
          projectId={project}
          kind={picking}
          title={picking === "character" ? "关联角色" : "关联道具"}
          exclude={
            picking === "character"
              ? (scene.character_card_ids ?? [])
              : (scene.prop_card_ids ?? [])
          }
          onClose={() => setPicking(undefined)}
          onChoose={(chosen) => {
            const field =
              picking === "character" ? "character_card_ids" : "prop_card_ids";
            onChange({
              [field]: [...(scene[field] ?? []), ...chosen.map((c) => c.id)],
            });
            setPicking(undefined);
          }}
        />
      )}
    </section>
  );
}
