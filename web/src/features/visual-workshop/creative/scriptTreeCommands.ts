import type { Script, ScriptEpisode, ScriptGroup, ScriptScene } from "./api";

type Episodes = Script["episodes"];
/** Structure changes only; XML validation, saving and navigation stay in the workspace. */
export function patchScriptItem<T extends { id: string }>(items: T[], id: string, patch: Partial<T>): T[] {
  return items.map((item) => item.id === id ? { ...item, ...patch } : item);
}

export function appendScriptShot(
  episodes: Episodes,
  episodeId: string,
  groupId: string,
  create: (group: ScriptGroup) => ScriptScene,
): Episodes {
  return episodes.map((episode) => episode.id === episodeId ? {
    ...episode,
    scenes: episode.scenes.map((group) => group.id === groupId ? {
      ...group, shots: [...group.shots, create(group)],
    } : group),
  } : episode);
}

export type ScriptDeletionTarget = { episode: string; group?: string; scene?: string };
type ResolvedDeletion =
  | { kind: "episode"; episode: ScriptEpisode }
  | { kind: "group"; episode: ScriptEpisode; group: ScriptGroup }
  | { kind: "shot"; episode: ScriptEpisode; group: ScriptGroup; shot: ScriptScene };

/** Resolve the requested depth exactly; an absent child never means its parent. */
export function resolveScriptDeletionTarget(
  episodes: Episodes,
  target: ScriptDeletionTarget | undefined,
): ResolvedDeletion | null {
  if (!target) return null;
  const episode = episodes.find((item) => item.id === target.episode);
  if (!episode) return null;
  const group = episode.scenes.find((item) => item.id === target.group);
  if (target.group !== undefined && !group) return null;
  if (target.scene !== undefined) {
    const shot = group?.shots.find((item) => item.id === target.scene);
    return group && shot ? { kind: "shot", episode, group, shot } : null;
  }
  return target.group !== undefined && group
    ? { kind: "group", episode, group }
    : { kind: "episode", episode };
}

export function removeScriptEntry(
  episodes: Episodes,
  target: ScriptDeletionTarget,
  destination: string,
): { episodes: Episodes; kind: "shot" | "group" | "episode" } | null {
  const resolved = resolveScriptDeletionTarget(episodes, target);
  if (!resolved) return null;
  const { episode } = resolved;
  if (resolved.kind === "shot") {
    const { group, shot } = resolved;
    return {
      kind: "shot",
      episodes: episodes.map((owner) => owner.id !== episode.id ? owner : {
        ...owner,
        scenes: owner.scenes.map((g) => g.id !== group.id ? g : {
          ...g, shots: g.shots.filter((item) => item.id !== shot.id),
        }),
      }),
    };
  }
  if (resolved.kind === "group") {
    const { group } = resolved;
    if (group.shots.length && !episode.scenes.some((g) => g.id === destination && g.id !== group.id)) return null;
    return {
      kind: "group",
      episodes: episodes.map((owner) => owner.id !== episode.id ? owner : {
        ...owner,
        scenes: owner.scenes.filter((g) => g.id !== group.id).map((g) => g.id === destination ? {
          ...g, shots: [...g.shots, ...group.shots],
        } : g),
      }),
    };
  }
  return { kind: "episode", episodes: episodes.filter((owner) => owner.id !== episode.id) };
}

export function retainScriptShotDrafts<T>(episodes: Episodes, drafts: Record<string, T>): Record<string, T> {
  const ids = new Set(episodes.flatMap((episode) => episode.scenes.flatMap((group) => group.shots.map((shot) => shot.id))));
  return Object.fromEntries(Object.entries(drafts).filter(([id]) => ids.has(id)));
}

export function moveScriptItem<T>(items: T[], id: (item: T) => string, active: string, delta: number) {
  const from = items.findIndex((item) => id(item) === active);
  const to = from + delta;
  if (from < 0 || to < 0 || to >= items.length) return items;
  const ordered = [...items];
  [ordered[from], ordered[to]] = [ordered[to], ordered[from]];
  return ordered;
}
