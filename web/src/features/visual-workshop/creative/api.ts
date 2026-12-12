import type { components } from "@generated/api";
import { api, unwrap } from "@platform/api/client";

type ScriptResponse = components["schemas"]["ScriptOut"];
export type ScriptGroup = Omit<
  components["schemas"]["ScriptScene"],
  "shots"
> & {
  shots: ScriptScene[];
};
export type ScriptEpisode = Omit<
  components["schemas"]["ScriptEpisode"],
  "scenes"
> & {
  scenes: ScriptGroup[];
};
export type Script = Omit<ScriptResponse, "episodes"> & {
  episodes: ScriptEpisode[];
};

function normalizedScript(value: ScriptResponse): Script {
  return {
    ...value,
    episodes: (value.episodes ?? []).map((episode) => ({
      ...episode,
      scenes: (episode.scenes ?? []).map((scene) => ({
        ...scene,
        scene_card_id: scene.scene_card_id ?? null,
        shots: (scene.shots ?? []).map((shot) => ({
          ...shot,
          setting_ids: shot.setting_ids ?? [],
          blocks: (shot.blocks ?? []).map(block => ({ ...block, speaker_card_id: block.speaker_card_id ?? null })),
          text: shot.text,
        })),
      })),
    })),
  };
}
// Existing production source IDs refer to script shots, not narrative scenes.
export type ScriptBlock = Omit<Required<components["schemas"]["ScriptBlock"]>, "mentions" | "speaker_setting_id"> & { speaker_setting_id?: string | null; mentions?: components["schemas"]["ScriptMention"][] };
export type ScriptScene = Omit<
  components["schemas"]["ScriptShot"],
  "blocks"
> & { blocks: ScriptBlock[]; text: string };
export type ScriptSource = components["schemas"]["ScriptSource"];
export type Card = components["schemas"]["CardOut"];
export type CardData = Partial<components["schemas"]["CardData"]> &
  Pick<components["schemas"]["CardData"], "title" | "kind">;
export type LibraryCardKind = Card["kind"];
export type CardKind = Exclude<LibraryCardKind, "storyboard">;
export type ScriptSeed = {
  scene: ScriptScene;
  context?: ScriptGroup;
  source: ScriptSource;
};

const script = "/v1/visual-workshop/projects/{project_id}/script";
const cards = "/v1/visual-workshop/projects/{project_id}/asset-cards";
const library = "/v1/visual-workshop/asset-cards";
const card = "/v1/visual-workshop/asset-cards/{card_id}";

export const scriptKey = (project: string) =>
  ["visual-script", project] as const;
export const cardsKey = ["visual-asset-cards"] as const;
export const projectCardsKey = (project: string) =>
  ["visual-project-cards", project] as const;
export type ReferenceImageInput =
  components["schemas"]["ReferenceImageRegistration"];
export type ReferenceImageResult =
  components["schemas"]["ReferenceImageRegistered"];

export async function listProjectCards(
  project_id: string,
  signal?: AbortSignal,
) {
  return unwrap(
    await api.GET(cards, { params: { path: { project_id } }, signal }),
  );
}

export async function registerReferenceImage(
  project_id: string,
  body: ReferenceImageInput,
) {
  return unwrap(
    await api.POST(
      "/v1/visual-workshop/projects/{project_id}/reference-images",
      { params: { path: { project_id } }, body },
    ),
  );
}

export async function getScript(project_id: string, signal?: AbortSignal) {
  return normalizedScript(
    await unwrap(
      await api.GET(script, { params: { path: { project_id } }, signal }),
    ),
  );
}

export async function saveScript(project_id: string, value: Script, signal?: AbortSignal) {
  return normalizedScript(
    await unwrap(
      await api.PUT(script, {
        signal,
        params: { path: { project_id } },
        body: {
          episodes: value.episodes.map((episode) => ({
            ...episode,
            scenes: episode.scenes.map((scene) => ({
              ...scene,
              shots: scene.shots.map(({ text: _projection, ...shot }) => shot),
            })),
          })),
          expected_revision: value.revision,
        },
      }),
    ),
  );
}

export async function listCards(signal?: AbortSignal) {
  return unwrap(await api.GET(library, { signal }));
}

export async function createCard(
  project_id: string | undefined,
  value: CardData,
  operationId?: string,
  signal?: AbortSignal,
) {
  const body = {
    archived: false,
    design: "",
    ...value,
  };
  const request = {
    body,
    signal,
    headers: operationId ? { "X-FPL-Operation-ID": operationId } : undefined,
  };
  return unwrap(
    project_id
      ? await api.POST(cards, { params: { path: { project_id } }, ...request })
      : await api.POST(library, request),
  );
}

export async function saveCard(
  value: Card,
  sync_confirmation?: string,
  signal?: AbortSignal,
  operationId?: string,
) {
  return unwrap(
    await api.PUT(card, {
      signal,
      headers: operationId ? { "X-FPL-Operation-ID": operationId } : undefined,
      params: { path: { card_id: value.id } },
      body: {
        kind: value.kind,
        title: value.title,
        design: value.design,
        voice_asset_id: value.voice_asset_id,
        source: value.source,
        parent_id: value.parent_id,
        parent_asset_id: value.parent_asset_id,
        candidate_task_ids: value.candidate_task_ids,
        candidate_asset_ids: value.candidate_asset_ids,
        adopted_asset_id: value.adopted_asset_id,
        model_asset_key: value.model_asset_key,
        archived: value.archived,
        expected_revision: value.revision,
        sync_confirmation,
      },
    }),
  );
}

export async function generateCard(
  project_id: string,
  card_id: string,
  body: components["schemas"]["CardGenerationIn"],
) {
  return unwrap(
    await api.POST(
      "/v1/visual-workshop/projects/{project_id}/asset-cards/{card_id}/generations",
      {
        params: { path: { project_id, card_id } },
        body,
      },
    ),
  );
}
