import { ScriptContentEditor, type ScriptXmlDraft } from "./ScriptContentEditor";
import { ScriptShotInspector } from "./ScriptShotInspector";
import { AssetChips } from "./ScriptAssets";
import { TextInputDialog } from "@shared/ui/TextInputDialog";
import { blocksText, newBlock } from "./scriptBlocks";
import "./script-blocks.css";
import { BoardMenu } from "../board/BoardMenu";
import { ScriptDirectory } from "./ScriptDirectory";
import { ScriptSceneOverview } from "./ScriptSceneOverview";
import { ScriptEpisodeOverview } from "./ScriptEpisodeOverview";
import type { VisualCanvasNode } from "../api";
import { WorkspaceSidebar } from "../WorkspaceSidebar";
import { CustomSelect } from "@shared/ui/CustomSelect";
import { ConfirmDialog } from "@shared/ui/ConfirmDialog";
import { useEffect, useRef, useState, type ReactNode } from "react";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import {
  ArrowDown,
  ArrowLeft,
  ArrowUp,
  ArrowUpDown,
  Box,
  Clapperboard,
  ChevronRight,
  FileText,
  Save,
  Shapes,
  Pencil,
  X,
} from "lucide-react";
import { apiErrorMessage } from "@platform/api/errors";
import { useNavigationGuard } from "@shared/ui/navigationGuards";
import {
  listProjectCards,
  projectCardsKey,
  getScript,
  saveScript,
  scriptKey,
  type Script,
  type ScriptScene,
  type ScriptGroup,
  type ScriptSeed,
} from "./api";
import { getStoryboard, saveStoryboard, type Shot } from "../storyboard/api";
import { emptyShot } from "../storyboard/shotPlans";
import { locateExcerpt } from "../storyboard/scriptSource";
import { visualWorkshopQueryKeys as keys } from "../queryKeys";
import { ScriptCardExtraction } from "./ScriptCardExtraction";
import "../previs/previs.css";
import "./creative.css";
import "./script-editor.css";
import "./script-overview.css";

type Navigate = (action: () => void | Promise<void>) => void;

const exampleScene = {
  heading: "室内 · 咖啡馆 · 夜",
  text: [
    "中景，固定机位，约8秒。咖啡馆角落亮着暖灯，桌上放着两杯咖啡和一封尚未拆开的信。",
    "林舟将信封轻轻推向对面的苏晚。苏晚放下咖啡杯，抬眼看向他。",
    "林舟：这封信是今天下午收到的，你先看看。",
    "苏晚：寄信的人，有留下名字吗？",
    "声音：窗外细雨、杯子轻放在桌面的声音。",
  ].join("\n\n"),
};

function move<T>(
  items: T[],
  id: (item: T) => string,
  active: string,
  delta: number,
) {
  const from = items.findIndex((item) => id(item) === active);
  const to = from + delta;
  if (from < 0 || to < 0 || to >= items.length) return items;
  const ordered = [...items];
  [ordered[from], ordered[to]] = [ordered[to], ordered[from]];
  return ordered;
}

export default function ScriptWorkspace({
  project,
  nodes = [],
  readOnly = false,
  activeWorkspace = true,
  renderHeader,
  onPrevis,
  onOpenStage,
  onOpenNode,
  initialSceneId,
  initialSource,
  onStoryboard,
  onPrepareShot,
  beforeStoryboardSave,
}: {
  project: string;
  nodes?: VisualCanvasNode[];
  initialSceneId?: string;
  initialSource?: Shot["source"];
  onStoryboard?: (id?: string) => void;
  onPrepareShot?: (shot: Shot) => Promise<Shot>;
  beforeStoryboardSave?: () => Promise<unknown>;
  readOnly?: boolean;
  activeWorkspace?: boolean;
  renderHeader?: (
    busy: boolean,
    navigate: Navigate,
    dirty: boolean,
  ) => ReactNode;
  onPrevis?: (seed: ScriptSeed) => void;
  onOpenStage?: (id: string) => void;
  onOpenNode?: (id: string) => void;
}) {
  const client = useQueryClient();
  const key = scriptKey(project);
  const script = useQuery({
    queryKey: key,
    queryFn: ({ signal }) => getScript(project, signal),
  });
  const board = useQuery({
    queryKey: keys.storyboard(project),
    queryFn: ({ signal }) => getStoryboard(project, signal),
  });
  const cards = useQuery({
    queryKey: projectCardsKey(project),
    queryFn: ({ signal }) => listProjectCards(project, signal),
  });
  const workspace = useRef<HTMLElement>(null);
  const [selection, setSelection] = useState<{
    scene: string;
    start: number;
    end: number;
  }>();
  const [linksOpen, setLinksOpen] = useState(false);
  const [target, setTarget] = useState("");
  const pendingShot = useRef<Shot | undefined>(undefined);
  const [draft, setDraft] = useState<Script>();
  const [xmlDrafts, setXmlDrafts] = useState<Record<string, ScriptXmlDraft>>({});
  const hasDraft = Boolean(draft) || Object.keys(xmlDrafts).length > 0;
  const current = draft ?? script.data;
  const [episodeId, setEpisodeId] = useState("");
  const [groupId, setGroupId] = useState("");
  const [deleteDestination, setDeleteDestination] = useState("");
  const [overview, setOverview] = useState(!initialSceneId);
  const [sceneId, setSceneId] = useState(initialSceneId ?? "");
  useEffect(() => {
    if (initialSceneId) {
      setSceneId(initialSceneId);
      setEpisodeId("");
      setGroupId("");
      setOverview(false);
    }
  }, [initialSceneId]);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const [extract, setExtract] = useState<ScriptSeed>();
  const [deleting, setDeleting] = useState<{
    episode: string;
    group?: string;
    scene?: string;
  }>();
  const [reloadOpen, setReloadOpen] = useState(false);
  const [renamingEpisode, setRenamingEpisode] = useState(false);
  const [editingGroup, setEditingGroup] = useState("");
  const flight = useRef(false);
  const leaving = useRef(false);
  const episode =
    current?.episodes.find((item) => item.id === episodeId) ??
    current?.episodes.find((item) =>
      item.scenes.some((group) =>
        group.shots.some((shot) => shot.id === sceneId),
      ),
    ) ??
    current?.episodes[0];
  const group =
    episode?.scenes.find((item) => item.id === groupId) ??
    episode?.scenes.find((item) =>
      item.shots.some((shot) => shot.id === sceneId),
    );
  const scene = overview
    ? undefined
    : group?.shots.find((item) => item.id === sceneId);
  function selectEntry(owner: string, group?: string, shot?: string) {
    setEpisodeId(owner);
    setGroupId(group ?? "");
    setSceneId(shot ?? "");
    setOverview(!shot);
    setSelection(undefined);
    setEditingGroup("");
    requestAnimationFrame(() => {
      const page =
        workspace.current?.querySelector<HTMLElement>(".creative-window");
      if (page) page.scrollTop = 0;
    });
  }
  function changeGroup(patch: Partial<ScriptGroup>) {
    if (episode && group)
      changeEpisode({
        scenes: episode.scenes.map((item) =>
          item.id === group.id ? { ...item, ...patch } : item,
        ),
      });
  }

  const activeScene = useRef(scene);
  activeScene.current = scene;
  useEffect(() => {
    const scene = activeScene.current;
    if (!scene || scene.id !== initialSceneId || !initialSource) return;
    const range = locateExcerpt(scene.text, initialSource);
    if (range) {
      setSelection({ scene: scene.id, ...range });
    }
  }, [scene?.id, initialSceneId, initialSource]);

  useEffect(() => {
    if (!hasDraft || !activeWorkspace) return;
    const warn = (event: BeforeUnloadEvent) => {
      if (!leaving.current) event.preventDefault();
    };
    window.addEventListener("beforeunload", warn);
    return () => window.removeEventListener("beforeunload", warn);
  }, [hasDraft, activeWorkspace]);

  function commit(action?: (saved?: Script) => void | Promise<void>) {
    if (flight.current) return;
    const invalid = Object.entries(xmlDrafts).find(([, value]) => value.error);
    if (invalid) {
      const shot = current?.episodes.flatMap(ep => ep.scenes.flatMap(group => group.shots)).find(shot => shot.id === invalid[0]);
      setError(`镜头「${shot?.title ?? "未命名"}」的 XML 尚未同步，请先修正源码或还原为当前内容。`);
      return;
    }
    flight.current = true;
    setBusy(true);
    setError("");
    void (async () => {
      try {
        let saved = current;
        if (draft && !readOnly) {
          saved = await saveScript(project, draft);
          client.setQueryData(key, saved);
          setDraft(undefined);
        }
        setXmlDrafts({});
        leaving.current = true;
        try {
          await action?.(saved);
        } finally {
          leaving.current = false;
        }
      } catch (failure) {
        setError(apiErrorMessage(failure));
      } finally {
        flight.current = false;
        setBusy(false);
      }
    })();
  }

  useNavigationGuard((resume) => {
    if (!activeWorkspace) return false;
    if (leaving.current || (!hasDraft && !flight.current)) return false;
    commit(() => resume());
    return true;
  });

  function updateEpisodes(episodes: Script["episodes"]) {
    if (current && !readOnly) {
      setDraft({ ...current, episodes });
      const ids = new Set(episodes.flatMap(ep => ep.scenes.flatMap(group => group.shots.map(shot => shot.id))));
      setXmlDrafts(values => Object.fromEntries(Object.entries(values).filter(([id]) => ids.has(id))));
    }
  }

  function changeEpisode(patch: Partial<Script["episodes"][number]>) {
    if (current && episode)
      updateEpisodes(
        current.episodes.map((item) =>
          item.id === episode.id ? { ...item, ...patch } : item,
        ),
      );
  }

  const deleteEpisode = current?.episodes.find(
    (item) => item.id === deleting?.episode,
  );
  const deleteGroup = deleteEpisode?.scenes.find(
    (item) => item.id === deleting?.group,
  );
  const deleteScene = deleteGroup?.shots.find(
    (item) => item.id === deleting?.scene,
  );
  function deleteEntry() {
    if (readOnly || busy || flight.current || !current || !deleteEpisode)
      return;
    let episodes = current.episodes;
    if (deleting?.scene && deleteGroup) {
      episodes = episodes.map((owner) =>
        owner.id !== deleteEpisode.id
          ? owner
          : {
              ...owner,
              scenes: owner.scenes.map((g) =>
                g.id !== deleteGroup.id
                  ? g
                  : {
                      ...g,
                      shots: g.shots.filter(
                        (shot) => shot.id !== deleting.scene,
                      ),
                    },
              ),
            },
      );
      if (scene?.id === deleting.scene)
        selectEntry(deleteEpisode.id, deleteGroup.id);
    } else if (deleteGroup) {
      if (
        deleteGroup.shots.length &&
        !deleteEpisode.scenes.some(
          (g) => g.id === deleteDestination && g.id !== deleteGroup.id,
        )
      )
        return;
      episodes = episodes.map((owner) =>
        owner.id !== deleteEpisode.id
          ? owner
          : {
              ...owner,
              scenes: owner.scenes
                .filter((g) => g.id !== deleteGroup.id)
                .map((g) =>
                  g.id === deleteDestination
                    ? { ...g, shots: [...g.shots, ...deleteGroup.shots] }
                    : g,
                ),
            },
      );
      selectEntry(deleteEpisode.id);
    } else {
      episodes = episodes.filter((owner) => owner.id !== deleteEpisode.id);
      if (episode?.id === deleteEpisode.id) selectEntry(episodes[0]?.id ?? "");
    }
    updateEpisodes(episodes);
    setDeleting(undefined);
    setSelection(undefined);
  }
  function changeScene(patch: Partial<ScriptScene>) {
    if (group && scene)
      changeGroup({
        shots: group.shots.map((item) =>
          item.id === scene.id ? { ...item, ...patch } : item,
        ),
      });
  }
  function moveShot(destination: string) {
    if (
      !episode ||
      !group ||
      !scene ||
      !episode.scenes.some((g) => g.id === destination)
    )
      return;
    changeEpisode({
      scenes: episode.scenes.map((g) =>
        g.id === group.id
          ? { ...g, shots: g.shots.filter((s) => s.id !== scene.id) }
          : g.id === destination
            ? { ...g, shots: [...g.shots, scene] }
            : g,
      ),
    });
    setGroupId(destination);
    setSelection(undefined);
  }

  function handoff(action: (seed: ScriptSeed) => void) {
    if (!scene) return;
    commit((saved) => {
      if (saved)
        action({
          scene,
          context: group,
          source: { scene_id: scene.id, revision: saved.revision },
        });
    });
  }

  const related = (board.data?.shots ?? []).filter((shot) =>
    scene
      ? shot.source?.scene_id === scene.id
      : overview &&
        (group ? group.shots : episode?.scenes.flatMap((g) => g.shots))?.some(
          (entry) => entry.id === shot.source?.scene_id,
        ),
  );
  const range = selection?.scene === scene?.id ? selection : undefined;
  function linkSelection() {
    if (!scene || !range || range.end <= range.start) return;
    const excerpt = scene.text.slice(range.start, range.end);
    commit(async (saved) => {
      if (!saved) return;
      const latest = await getStoryboard(project);
      const previous = target
        ? latest.shots.find((shot) => shot.id === target)
        : undefined;
      if (target && !previous) throw new Error("目标镜头已删除，请重新选择");
      let shot: Shot = {
        ...(previous ?? emptyShot(excerpt.slice(0, 32))),
        ...(!previous ? { description: excerpt } : {}),
        source: {
          scene_id: scene.id,
          revision: saved.revision,
          excerpt,
          start: range.start,
          end: range.end,
        },
      };
      if (onPrepareShot && (!previous || !shot.video_node_id)) {
        if (
          JSON.stringify(pendingShot.current?.source) ===
          JSON.stringify(shot.source)
        )
          shot = pendingShot.current!;
        else pendingShot.current = shot;
        shot = await onPrepareShot(shot);
        pendingShot.current = shot;
      }
      await beforeStoryboardSave?.();
      const updated = await saveStoryboard(project, {
        ...latest,
        shots: previous
          ? latest.shots.map((item) => (item.id === shot.id ? shot : item))
          : [...latest.shots, shot],
      });
      client.setQueryData(keys.storyboard(project), updated);
      pendingShot.current = undefined;
      onStoryboard?.(shot.id);
    });
  }

  return (
    <section
      ref={workspace}
      className="visual-previs-library visual-script"
      aria-label="分集剧本"
    >
      {renderHeader?.(busy, (action) => commit(action), hasDraft)}
      <div className="visual-previs-layout script-linked-layout">
        <WorkspaceSidebar label="剧本" icon={FileText}>
          <aside className="visual-previs-scenes" aria-label="集、场景与镜头">
            <ScriptDirectory
              episodes={current?.episodes ?? []}
              selectedEpisode={episode?.id}
              selectedScene={scene?.id}
              selectedGroup={group?.id}
              targetScene={initialSceneId}
              busy={busy || !current}
              readOnly={readOnly}
              onDelete={(episode, group, scene) => {
                setDeleteDestination("");
                setDeleting({ episode, group, scene });
              }}
              onSelect={selectEntry}
              onNewEpisode={() => {
                if (!current) return;
                const id = crypto.randomUUID();
                updateEpisodes([
                  ...current.episodes,
                  {
                    id,
                    title: `第 ${current.episodes.length + 1} 集`,
                    scenes: [],
                  },
                ]);
                selectEntry(id);
                return id;
              }}
              onNewGroup={(ownerId) => {
                if (!current) return;
                const id = crypto.randomUUID();
                updateEpisodes(
                  current.episodes.map((item) =>
                    item.id === ownerId
                      ? {
                          ...item,
                          scenes: [
                            ...item.scenes,
                            {
                              id,
                              title: `场景 ${String(item.scenes.length + 1).padStart(2, "0")}`,
                              shots: [],
                              scene_card_id: null,
                              character_card_ids: [],
                              prop_card_ids: [],
                              interior: "",
                              location: "",
                              time: "",
                              characters: "",
                              props: "",
                              synopsis: "",
                              atmosphere: "",
                              cinematography: "",
                            },
                          ],
                        }
                      : item,
                  ),
                );
                selectEntry(ownerId, id);
                return id;
              }}
              onNewScene={(ownerId, groupId) => {
                if (!current) return;
                const id = crypto.randomUUID();
                updateEpisodes(
                  current.episodes.map((item) =>
                    item.id === ownerId
                      ? {
                          ...item,
                          scenes: item.scenes.map((g) =>
                            g.id === groupId
                              ? {
                                  ...g,
                                  shots: [
                                    ...g.shots,
                                    {
                                      id,
                                      title: `镜头 ${String(g.shots.length + 1).padStart(2, "0")}`,
                                      ...exampleScene,
                                      blocks: [
                                        newBlock(
                                          "narrative",
                                          exampleScene.text,
                                        ),
                                      ],
                                    },
                                  ],
                                }
                              : g,
                          ),
                        }
                      : item,
                  ),
                );
                selectEntry(ownerId, groupId, id);
              }}
            />
          </aside>
        </WorkspaceSidebar>
        <div className="creative-window">
          <header className="creative-toolbar script-document-toolbar">
            <button
              className="creative-quiet"
              aria-expanded={linksOpen}
              onClick={() => setLinksOpen(!linksOpen)}
            >
              <Clapperboard size={16} />
              关联分镜 {related.length}
            </button>
            {!readOnly && (
              <div className="script-document-actions">
                <button
                  aria-label="保存剧本"
                  title="保存剧本"
                  className="creative-primary"
                  disabled={!hasDraft || busy}
                  onClick={() => commit()}
                >
                  <Save size={14} aria-hidden />
                  <span>保存剧本</span>
                </button>
                {scene && (
                  <button
                    className="creative-quiet"
                    title="提取设定"
                    aria-label="提取设定"
                    disabled={busy || !scene.text.trim()}
                    onClick={() => handoff(setExtract)}
                  >
                    <Shapes size={14} aria-hidden />
                    <span>提取设定</span>
                  </button>
                )}
                {scene && onPrevis && (
                  <button
                    className="creative-quiet"
                    title="转为白模预演"
                    aria-label="转为白模预演"
                    disabled={busy || !scene.text.trim()}
                    onClick={() => handoff(onPrevis)}
                  >
                    <Box size={14} aria-hidden />
                    <span>转为白模预演</span>
                  </button>
                )}
              </div>
            )}
          </header>
          {error && (
            <div className="creative-feedback" role="alert">
              {error}{" "}
              {hasDraft && (
                <button
                  className="creative-quiet"
                  disabled={busy}
                  onClick={() => setReloadOpen(true)}
                >
                  载入服务器版本
                </button>
              )}
            </div>
          )}
          {script.isPending && (
            <p className="creative-feedback" role="status">
              正在读取剧本…
            </p>
          )}
          {script.isError && (
            <p className="creative-feedback" role="alert">
              {apiErrorMessage(script.error)}
            </p>
          )}
          {episode ? (
            <div
              className={`script-page${overview ? " script-episode-page" : " is-block-workspace"}`}
            >
              {overview && (
                <header className="script-overview-title">
                  {group && (
                    <button
                      className="script-parent-back"
                      disabled={busy}
                      aria-label="返回分集"
                      title="返回分集"
                      onClick={() => selectEntry(episode.id)}
                    >
                      <ArrowLeft size={16} />
                    </button>
                  )}
                  <div>
                    {group && editingGroup === group.id && !readOnly ? (
                      <input
                        className="script-overview-name"
                        aria-label="场景名称"
                        value={group.title}
                        maxLength={120}
                        disabled={busy}
                        onChange={(event) =>
                          changeGroup({ title: event.target.value })
                        }
                      />
                    ) : (
                      <h1>{group?.title ?? episode.title}</h1>
                    )}
                    <span className="script-header-meta">
                      {group
                        ? `${group.shots.length} 镜`
                        : `${episode.scenes.length} 场 · ${episode.scenes.reduce((n, g) => n + g.shots.length, 0)} 镜`}
                    </span>
                    {group &&
                      [group.interior, group.location, group.time].some(
                        Boolean,
                      ) && (
                        <span className="script-header-context">
                          {[group.interior, group.location, group.time]
                            .filter(Boolean)
                            .join(" · ")}
                        </span>
                      )}
                  </div>
                  {!readOnly &&
                    (group ? (
                      <button
                        className="creative-quiet"
                        disabled={busy}
                        aria-expanded={editingGroup === group.id}
                        aria-controls="script-scene-settings"
                        onClick={() =>
                          setEditingGroup(
                            editingGroup === group.id ? "" : group.id,
                          )
                        }
                      >
                        <Pencil size={14} />
                        {editingGroup === group.id ? "收起设定" : "编辑场景"}
                      </button>
                    ) : (
                      <BoardMenu
                        label="分集操作"
                        triggerClassName="script-overview-menu"
                        items={[
                          {
                            label: "重命名本集",
                            icon: <Pencil size={14} />,
                            disabled: busy,
                            onSelect: () => setRenamingEpisode(true),
                          },
                          ...(current && current.episodes.length > 1
                            ? [-1, 1].map((delta) => ({
                                label: delta < 0 ? "上移本集" : "下移本集",
                                icon:
                                  delta < 0 ? (
                                    <ArrowUp size={14} />
                                  ) : (
                                    <ArrowDown size={14} />
                                  ),
                                disabled:
                                  busy ||
                                  current.episodes.indexOf(episode) + delta <
                                    0 ||
                                  current.episodes.indexOf(episode) + delta >=
                                    current.episodes.length,
                                onSelect: () =>
                                  updateEpisodes(
                                    move(
                                      current.episodes,
                                      (item) => item.id,
                                      episode.id,
                                      delta,
                                    ),
                                  ),
                              }))
                            : []),
                        ]}
                      />
                    ))}
                </header>
              )}
              {overview ? (
                <>
                  {group && editingGroup === group.id && (
                    <section
                      className="script-scene-edit-panel"
                      id="script-scene-settings"
                      aria-label="编辑场景设定"
                    >
                      <ScriptSceneOverview
                        scene={group}
                        busy={busy}
                        readOnly={readOnly}
                        onChange={changeGroup}
                      />
                    </section>
                  )}
                  {group && editingGroup !== group.id && (
                    <div className="script-scene-reading">
                      {group.synopsis && <p>{group.synopsis}</p>}
                      {group.character_card_ids?.length || group.characters ? (
                        <AssetChips
                          ids={group.character_card_ids ?? []}
                          names={group.characters}
                          cards={cards.data ?? []}
                        />
                      ) : null}
                      {group.prop_card_ids?.length || group.props ? (
                        <AssetChips
                          ids={group.prop_card_ids ?? []}
                          names={group.props}
                          cards={cards.data ?? []}
                        />
                      ) : null}
                      {(group.atmosphere || group.cinematography) && (
                        <details className="script-extra-settings">
                          <summary>场景说明</summary>
                          {group.atmosphere && <p>{group.atmosphere}</p>}
                          {group.cinematography && (
                            <p>{group.cinematography}</p>
                          )}
                        </details>
                      )}
                    </div>
                  )}
                  {(group ? [group] : episode.scenes).map((g) => (
                    <section className="script-scene-section" key={g.id}>
                      {!group && (
                        <header className="script-scene-section-heading">
                          <button
                            className="script-scene-title-link"
                            disabled={busy}
                            onClick={() => selectEntry(episode.id, g.id)}
                          >
                            {g.title}
                            <ChevronRight size={16} />
                          </button>
                          <span>
                            {g.shots.length} 镜
                            {[g.interior, g.location, g.time].some(Boolean)
                              ? ` · ${[g.interior, g.location, g.time].filter(Boolean).join(" · ")}`
                              : ""}
                          </span>
                          {!readOnly && episode.scenes.length > 1 && (
                            <BoardMenu
                              label={`调整场景顺序 ${g.title}`}
                              triggerClassName="script-overview-menu"
                              items={[-1, 1].map((delta) => ({
                                label: delta < 0 ? "上移场景" : "下移场景",
                                icon:
                                  delta < 0 ? (
                                    <ArrowUp size={14} />
                                  ) : (
                                    <ArrowDown size={14} />
                                  ),
                                disabled:
                                  busy ||
                                  episode.scenes.indexOf(g) + delta < 0 ||
                                  episode.scenes.indexOf(g) + delta >=
                                    episode.scenes.length,
                                onSelect: () =>
                                  changeEpisode({
                                    scenes: move(
                                      episode.scenes,
                                      (item) => item.id,
                                      g.id,
                                      delta,
                                    ),
                                  }),
                              }))}
                            />
                          )}
                        </header>
                      )}
                      <ScriptEpisodeOverview
                        showHeading={false}
                        episode={{ id: g.id, title: g.title, scenes: g.shots }}
                        shots={board.data?.shots ?? []}
                        nodes={nodes}
                        busy={busy}
                        readOnly={readOnly}
                        onOrder={(shots) =>
                          changeEpisode({
                            scenes: episode.scenes.map((item) =>
                              item.id === g.id ? { ...item, shots } : item,
                            ),
                          })
                        }
                        onEdit={(id) => selectEntry(episode.id, g.id, id)}
                        onProduction={
                          onStoryboard
                            ? (id) => commit(() => onStoryboard(id))
                            : undefined
                        }
                      />
                      {!g.shots.length && (
                        <p>此场景还没有镜头，可从左侧新建镜头。</p>
                      )}
                    </section>
                  ))}
                  {!episode.scenes.length && (
                    <p>本集还没有场景，可从左侧新建场景。</p>
                  )}
                </>
              ) : scene ? (
                <div className="script-shot-layout">
                  <section className="script-shot-editor" aria-label="镜头文稿">
                    <div className="script-title-line">
                      <button
                        className="script-parent-back"
                        disabled={busy}
                        aria-label="返回场景"
                        title="返回场景"
                        onClick={() => selectEntry(episode.id, group?.id)}
                      >
                        <ArrowLeft size={16} />
                      </button>
                      {readOnly ? (
                        <h2>{scene.title}</h2>
                      ) : (
                        <input
                          className="script-title"
                          aria-label="镜头名称"
                          value={scene.title}
                          disabled={busy}
                          maxLength={120}
                          onChange={(event) =>
                            changeScene({ title: event.target.value })
                          }
                        />
                      )}
                      {!readOnly && (
                        <BoardMenu
                          label="调整本镜头顺序"
                          triggerIcon={<ArrowUpDown size={14} aria-hidden />}
                          triggerClassName="script-sort-trigger"
                          items={[-1, 1].map((delta) => ({
                            label: delta < 0 ? "上移本镜头" : "下移本镜头",
                            icon:
                              delta < 0 ? (
                                <ArrowUp size={14} />
                              ) : (
                                <ArrowDown size={14} />
                              ),
                            disabled:
                              busy ||
                              (group?.shots.indexOf(scene) ?? 0) + delta < 0 ||
                              (group?.shots.indexOf(scene) ?? 0) + delta >=
                                (group?.shots.length ?? 0),
                            onSelect: () =>
                              group &&
                              changeGroup({
                                shots: move(
                                  group.shots,
                                  (item) => item.id,
                                  scene.id,
                                  delta,
                                ),
                              }),
                          }))}
                        />
                      )}
                    </div>
                    {readOnly ? (
                      scene.heading ? (
                        <p className="script-shot-heading">{scene.heading}</p>
                      ) : null
                    ) : (
                      <input
                        className="script-location"
                        aria-label="场景信息"
                        placeholder="室内 · 咖啡馆 · 夜"
                        value={scene.heading ?? ""}
                        disabled={busy}
                        maxLength={240}
                        onChange={(event) =>
                          changeScene({ heading: event.target.value })
                        }
                      />
                    )}
                    <ScriptContentEditor
                      key={scene.id}
                      blocks={scene.blocks}
                      xmlDraft={xmlDrafts[scene.id]}
                      onXmlDraftChange={value => setXmlDrafts(values => {
                        const next = { ...values };
                        if (value) next[scene.id] = value;
                        else delete next[scene.id];
                        return next;
                      })}
                      busy={busy}
                      readOnly={readOnly}
                      locate={
                        scene.id === initialSceneId
                          ? initialSource
                            ? locateExcerpt(scene.text, initialSource)
                            : undefined
                          : undefined
                      }
                      onChange={(blocks) => {
                        changeScene({ blocks, text: blocksText(blocks) });
                        setXmlDrafts(values => {
                          const next = { ...values };
                          delete next[scene.id];
                          return next;
                        });
                        setSelection(undefined);
                      }}
                      onSelection={(start, end) => {
                        setSelection({ scene: scene.id, start, end });
                        setLinksOpen(true);
                      }}
                    />
                    <footer className="script-block-footer">
                      {scene.blocks.length} 个 Block ·{" "}
                      {scene.text.length.toLocaleString()} / 12,000 字
                      <span>{hasDraft ? "有未保存修改" : "已保存"}</span>
                    </footer>
                    {cards.isError && (
                      <p role="alert">
                        素材读取失败
                        <button onClick={() => void cards.refetch()}>
                          重试
                        </button>
                      </p>
                    )}
                  </section>
                  {group && activeWorkspace && (
                    <ScriptShotInspector
                      key={scene.id}
                      project={project}
                      scene={group}
                      groups={episode.scenes}
                      cards={cards.data ?? []}
                      nodes={nodes}
                      productions={related}
                      busy={busy}
                      readOnly={readOnly}
                      onMove={moveShot}
                      onEditScene={() => selectEntry(episode.id, group.id)}
                      onOpenStage={
                        onOpenStage
                          ? (id) => commit(() => onOpenStage(id))
                          : undefined
                      }
                      onOpenNode={
                        onOpenNode
                          ? (id) => commit(() => onOpenNode(id))
                          : undefined
                      }
                    />
                  )}
                </div>
              ) : (
                <p>本集还没有场景。</p>
              )}
            </div>
          ) : (
            current && <p className="creative-feedback">这个项目还没有剧本。</p>
          )}
        </div>
        <aside
          className="script-linked-shots"
          aria-label="剧本关联镜头"
          hidden={!linksOpen}
          onKeyDown={(event) => {
            if (event.key === "Escape") setLinksOpen(false);
          }}
        >
          <header className="script-linked-heading">
            <h2>
              <Clapperboard size={16} aria-hidden />
              关联分镜 <small>{related.length}</small>
            </h2>
            <button
              className="creative-quiet script-linked-close"
              aria-label="关闭关联分镜"
              onClick={() => setLinksOpen(false)}
            >
              <X size={16} />
            </button>
          </header>
          {!readOnly && scene && (
            <section
              className="script-link-selection"
              aria-label="选段关联镜头"
            >
              <h3>选段关联镜头</h3>
              <blockquote className={range ? "has-selection" : ""}>
                {(range && scene?.text.slice(range.start, range.end)) ||
                  (scene
                    ? "在正文中选中动作或对白"
                    : "先选择分镜，再在正文中选取片段")}
              </blockquote>
              <CustomSelect
                ariaLabel="选段关联目标"
                value={target}
                onChange={setTarget}
                options={[
                  { value: "", label: "新建镜头" },
                  ...(board.data?.shots ?? []).map((shot) => ({
                    value: shot.id,
                    label: shot.title,
                  })),
                ]}
              />
              <button
                className="creative-primary script-link-submit"
                disabled={
                  busy || !range || range.end <= range.start || !board.data
                }
                onClick={linkSelection}
              >
                {target ? "关联到镜头" : "从选段新建镜头"}
              </button>
            </section>
          )}
          {board.isError && (
            <p role="alert">
              关联分镜读取失败
              <button onClick={() => void board.refetch()}>重试</button>
            </p>
          )}
          <div className="script-linked-list">
            {related.map((shot) => (
              <article key={shot.id}>
                <button
                  aria-label={shot.title}
                  onClick={() => commit(() => onStoryboard?.(shot.id))}
                >
                  <span className="script-linked-number">
                    {String(
                      (board.data?.shots.indexOf(shot) ?? 0) + 1,
                    ).padStart(2, "0")}
                  </span>
                  <span className="script-linked-copy">
                    <strong>{shot.title}</strong>
                    <span>
                      {shot.source?.excerpt ||
                        shot.description ||
                        "已关联本分镜"}
                    </span>
                  </span>
                  <ChevronRight size={14} aria-hidden />
                </button>
                {shot.source?.excerpt &&
                  scene &&
                  !locateExcerpt(scene.text, shot.source) && (
                    <small>原文已变化，保留了关联时的选段</small>
                  )}
              </article>
            ))}
            {!related.length && !board.isError && (
              <p className="script-linked-empty">
                {scene
                  ? "本分镜还没有关联分镜"
                  : overview
                    ? "本集还没有关联制作"
                    : "选择分镜后查看关联分镜"}
              </p>
            )}
          </div>
        </aside>
      </div>
      <TextInputDialog
        open={renamingEpisode}
        title="重命名本集"
        label="分集名称"
        initialValue={episode?.title ?? ""}
        maxLength={120}
        pending={busy}
        confirmLabel="完成"
        onCancel={() => setRenamingEpisode(false)}
        onConfirm={(title) => {
          changeEpisode({ title });
          setRenamingEpisode(false);
        }}
      />
      <ConfirmDialog
        open={Boolean(deleteEpisode)}
        title={`删除${deleting?.scene ? "镜头" : deleting?.group ? "场景" : "整集"}“${deleteScene?.title ?? deleteGroup?.title ?? deleteEpisode?.title ?? ""}”？`}
        description={
          <>
            {!deleting?.scene && !deleting?.group && (
              <p>
                将删除本集及其全部{" "}
                {deleteEpisode?.scenes.reduce(
                  (n, g) => n + g.shots.length,
                  0,
                ) ?? 0}{" "}
                个镜头。
              </p>
            )}
            {deleteGroup &&
              !deleting?.scene &&
              deleteGroup.shots.length > 0 && (
                <label>
                  先将 {deleteGroup.shots.length} 个镜头移动到
                  <CustomSelect
                    ariaLabel="删除场景前移动镜头"
                    value={deleteDestination}
                    onChange={setDeleteDestination}
                    options={[
                      { value: "", label: "请选择接收场景" },
                      ...(deleteEpisode?.scenes
                        .filter((g) => g.id !== deleteGroup.id)
                        .map((g) => ({ value: g.id, label: g.title })) ?? []),
                    ]}
                  />
                  {deleteEpisode?.scenes.length === 1 && (
                    <p>请先新建一个接收场景。</p>
                  )}
                </label>
              )}
            <p>
              确认后从当前草稿移除，保存剧本后生效。已关联的分镜和素材会保留。
            </p>
          </>
        }
        confirmLabel="删除"
        confirmDisabled={
          busy ||
          readOnly ||
          Boolean(
            deleteGroup &&
              !deleting?.scene &&
              deleteGroup.shots.length &&
              !deleteDestination,
          )
        }
        onCancel={() => setDeleting(undefined)}
        onConfirm={deleteEntry}
      />
      <ConfirmDialog
        open={reloadOpen}
        title="载入服务器版本？"
        description="载入服务器版本会舍弃当前草稿。"
        confirmLabel="载入"
        pending={busy}
        onCancel={() => setReloadOpen(false)}
        onConfirm={async () => {
          if (flight.current) return;
          flight.current = true;
          setBusy(true);
          try {
            const result = await script.refetch();
            if (result.isSuccess) {
              setDraft(undefined);
              setXmlDrafts({});
              setSelection(undefined);
              setError("");
              setReloadOpen(false);
            } else setError(apiErrorMessage(result.error));
          } finally {
            flight.current = false;
            setBusy(false);
          }
        }}
      />
      {extract && (
        <ScriptCardExtraction
          project={project}
          seed={extract}
          onClose={() => setExtract(undefined)}
        />
      )}
    </section>
  );
}
