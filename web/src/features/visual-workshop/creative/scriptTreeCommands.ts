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

export function removeScriptEntry(
  episodes: Episodes,
  episode: ScriptEpisode,
  group: ScriptGroup | undefined,
  shotId: string | undefined,
  destination: string,
): { episodes: Episodes; kind: "shot" | "group" | "episode" } | null {
  if (shotId && group) return {
    kind: "shot",
    episodes: episodes.map((owner) => owner.id !== episode.id ? owner : {
      ...owner,
      scenes: owner.scenes.map((g) => g.id !== group.id ? g : {
        ...g, shots: g.shots.filter((shot) => shot.id !== shotId),
      }),
    }),
  };
  if (group) {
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
