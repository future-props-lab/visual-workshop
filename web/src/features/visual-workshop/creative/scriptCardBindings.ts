import type { LibraryCardKind, Script, ScriptBlock, ScriptGroup } from "./api";
import { blockPrefix, isSpeech } from "./scriptBlocks";

export const scriptBindingLabels: Record<LibraryCardKind, string> = {
  character: "人物", scene: "场景", prop: "道具", storyboard: "分镜",
};

export type ScriptBindingTarget = {
  id: string;
  label: string;
  detail: string;
  sceneIds: string[];
  cardIds: string[];
};

const names = (text: string) => text.split(/[、，,;；\n]/).map(name => name.trim()).filter(Boolean);
export const speakerName = (block: ScriptBlock) => isSpeech(block.kind)
  ? (block.speaker_name || blockPrefix(block).replace(/[：:]\s*$/, "")).trim()
  : "";

function sceneNames(scene: ScriptGroup, kind: "character" | "prop") {
  return [...new Set([
    ...names((kind === "character" ? scene.characters : scene.props) ?? ""),
    ...Object.keys(scene[`${kind}_bindings`] ?? {}),
    ...(kind === "character" ? scene.shots.flatMap(shot => shot.blocks.map(speakerName)) : []),
  ].filter(Boolean))];
}

/** Names are explicit script entries; prose is never guessed or sent to a model. */
export function scriptBindingTargets(script: Script, kind: LibraryCardKind): ScriptBindingTarget[] {
  if (kind === "storyboard") return [];
  const targets = new Map<string, ScriptBindingTarget>();
  for (const episode of script.episodes) for (const scene of episode.scenes) {
    for (const name of kind === "scene" ? [scene.location || scene.title] : sceneNames(scene, kind)) {
      const id = kind === "scene" ? scene.id : JSON.stringify([kind, name]);
      const target = targets.get(id) ?? { id, label: name, detail: "", sceneIds: [], cardIds: [] };
      target.sceneIds.push(scene.id);
      target.detail = [target.detail, `${episode.title} / ${scene.title}`].filter(Boolean).join("、");
      const bound = kind === "scene" ? [scene.scene_card_id] : [
        scene[`${kind}_bindings`]?.[name],
        ...(kind === "character" ? scene.shots.flatMap(shot => shot.blocks
          .filter(block => speakerName(block) === name).map(block => block.speaker_card_id)) : []),
      ];
      target.cardIds = [...new Set([...target.cardIds, ...bound.filter((id): id is string => !!id)])];
      targets.set(id, target);
    }
  }
  return [...targets.values()];
}

/** Only update this card's selected subjects; preserve text, IDs and other cards. */
export function setScriptCardBinding(
  script: Script, kind: LibraryCardKind, cardId: string, target: ScriptBindingTarget, bind: boolean,
): Script {
  if (kind === "storyboard") return script;
  if (bind && target.cardIds.some(id => id !== cardId))
    throw new Error("此剧本对象已绑定其他设定卡，请先解除原绑定。");
  return {
    ...script,
    episodes: script.episodes.map(episode => ({
      ...episode,
      scenes: episode.scenes.map(scene => {
        if (!target.sceneIds.includes(scene.id)) return scene;
        if (kind === "scene") return {
          ...scene, scene_card_id: bind ? cardId : scene.scene_card_id === cardId ? null : scene.scene_card_id,
        };
        const field = `${kind}_bindings` as const;
        const idsField = `${kind}_card_ids` as const;
        const bindings: Record<string, string> = { ...scene[field] };
        if (bind) bindings[target.label] = cardId;
        else if (bindings[target.label] === cardId) delete bindings[target.label];
        const shots = kind === "character" ? scene.shots.map(shot => ({
          ...shot,
          blocks: shot.blocks.map(block => speakerName(block) === target.label
            ? { ...block, speaker_card_id: bind ? cardId : block.speaker_card_id === cardId ? null : block.speaker_card_id }
            : block),
        })) : scene.shots;
        const stillUsed = Object.values(bindings).includes(cardId) || (kind === "character" &&
          shots.some(shot => shot.blocks.some(block => block.speaker_card_id === cardId)));
        const ids = (scene[idsField] ?? []).filter(id => id !== cardId || stillUsed);
        return { ...scene, [field]: bindings, [idsField]: [...new Set([...ids, ...(bind ? [cardId] : [])])], shots };
      }),
    })),
  };
}
