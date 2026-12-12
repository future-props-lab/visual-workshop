import { useMemo } from "react";
import { useQueryClient } from "@tanstack/react-query";
import { getMe } from "@features/accounts/api";
import {
  importLibraryAssets,
  invalidateFileScope,
  useAssetWriteScope,
  checkAssetReceipt,
} from "@features/files";
import {
  projectModelAssetId,
  projectModelPath,
  projectModelsKey,
} from "../previs/projectModels";
import { saveCard, type Card } from "./api";
import type { PickedCardAsset } from "./CardAssetPicker";
import { cardCandidateIds } from "./cardImages";

type Selection = {
  card: Card;
  picked: Record<string, PickedCardAsset>;
  generatedProject?: string | null;
  candidates: readonly string[];
  aliases: ReadonlyMap<string, string>;
};
type Kind = "image" | "audio" | "model";

function sources({ card, picked, generatedProject }: Selection) {
  const groups = new Map<string, Map<string, Kind>>();
  function add(id: string | null | undefined, kind: Kind, key = id) {
    if (!id || !key) return;
    // An explicit library selection takes precedence over saved project metadata.
    const item = picked[key];
    const project = item
      ? item.projectId
      : (kind === "image" && generatedProject) || card.media_projects?.[id];
    if (!project) return;
    const batch = groups.get(project) ?? new Map<string, Kind>();
    if (batch.has(id)) throw new Error("同一素材不能用于不同的媒体类型。");
    batch.set(id, kind);
    groups.set(project, batch);
  }
  add(card.adopted_asset_id, "image");
  add(card.voice_asset_id, "audio");
  add(projectModelAssetId(card.model_asset_key), "model", card.model_asset_key);
  return groups;
}

// Keep completed copies and operation IDs for the lifetime of this editor.
// Losing write access cancels continuations, including a delayed confirmation.
export function useCardLibraryCopies(cardId: string, readOnly: boolean) {
  const client = useQueryClient();
  const scope = useAssetWriteScope(cardId, readOnly);
  const { owner } = scope;
  const copies = useMemo(() => new Map<string, string>(), [owner, cardId]);

  async function verifyAccount(active: AbortSignal) {
    active.throwIfAborted();
    const account = await getMe();
    active.throwIfAborted();
    if (
      account.user.id !== owner ||
      !account.permission_keys?.includes("content.write")
    )
      throw new Error("账号或写入权限已变化，请在原账号核对总文件库。");
  }

  async function prepare(selection: Selection, active: AbortSignal) {
    active.throwIfAborted();
    const groups = sources(selection);
    const mapped = new Map<string, string>();
    if (groups.size) await verifyAccount(active);
    for (const [sourceProjectId, batch] of groups) {
      const assetIds = [...batch.keys()].filter((id) => !copies.has(id));
      if (assetIds.length) {
        active.throwIfAborted();
        const key = JSON.stringify([sourceProjectId, assetIds]);
        const operationId = scope.operation(key);
        const result = await importLibraryAssets({
          sourceProjectId,
          assetIds,
          operationId,
          signal: active,
        });
        active.throwIfAborted();
        checkAssetReceipt(result?.items, assetIds, null);
        for (const [i, file] of result.items.entries()) {
          const kind = batch.get(assetIds[i]);
          if (
            kind === "model"
              ? file.mime_type !== "model/gltf-binary"
              : file.media_kind !== kind
          )
            throw new Error("复制回执的媒体类型不符，请核对总文件库。");
        }
        await verifyAccount(active);
        active.throwIfAborted();
        for (const [i, id] of assetIds.entries())
          copies.set(id, result.items[i].id);
        scope.complete(key);
        void invalidateFileScope(client);
        void client.invalidateQueries({
          queryKey: projectModelsKey("library"),
        });
      }
      for (const id of batch.keys()) mapped.set(id, copies.get(id)!);
    }
    const { card, candidates, aliases } = selection;
    const resolve = (id?: string | null) => (id ? (mapped.get(id) ?? id) : id);
    const adopted = resolve(card.adopted_asset_id);
    const model = projectModelAssetId(card.model_asset_key);
    const copiedModel = model && mapped.get(model);
    return {
      ...card,
      adopted_asset_id: adopted,
      candidate_asset_ids: cardCandidateIds(
        { ...card, adopted_asset_id: adopted },
        candidates,
        new Map([...aliases, ...copies]),
      ),
      voice_asset_id: resolve(card.voice_asset_id),
      model_asset_key: copiedModel
        ? projectModelPath(copiedModel)
        : card.model_asset_key,
    };
  }
  async function save(
    selection: Selection,
    confirmation: string | undefined,
    active: AbortSignal,
  ) {
    const prepared = await prepare(selection, active);
    active.throwIfAborted();
    // The same write can be reconciled after a lost response. A changed draft
    // or a new confirmation must pass its own revision and impact checks.
    const key = JSON.stringify(["save", prepared, confirmation]);
    const result = await saveCard(
      prepared,
      confirmation,
      active,
      scope.operation(key),
    );
    active.throwIfAborted();
    if (
      result?.id !== cardId ||
      result.kind !== prepared.kind ||
      result.revision !== prepared.revision + 1
    )
      throw new Error(
        "设定卡保存回执与当前版本不符，请保留草稿并核对已保存版本。",
      );
    scope.complete(key);
    return result;
  }
  return { copies, signal: scope.signal, prepare, save };
}
