import {
  ChevronDown,
  ChevronRight,
  Clapperboard,
  FileText,
  Folder,
  Plus,
  Search,
  Trash2,
} from "lucide-react";
import { useEffect, useState } from "react";
import type { Script } from "./api";

export function ScriptDirectory({
  episodes,
  selectedEpisode,
  selectedGroup,
  selectedScene,
  targetScene,
  busy,
  readOnly,
  onSelect,
  onNewEpisode,
  onNewGroup,
  onNewScene,
  onDelete,
}: {
  episodes: Script["episodes"];
  selectedEpisode?: string;
  selectedGroup?: string;
  selectedScene?: string;
  targetScene?: string;
  busy: boolean;
  readOnly: boolean;
  onSelect: (episode: string, group?: string, shot?: string) => void;
  onNewEpisode: () => string | undefined;
  onNewGroup: (episode: string) => string | undefined;
  onNewScene: (episode: string, group: string) => void;
  onDelete: (episode: string, group?: string, shot?: string) => void;
}) {
  const [expanded, setExpanded] = useState<Set<string>>(new Set());
  const [search, setSearch] = useState("");
  const reveal = (...ids: string[]) =>
    setExpanded((old) => new Set([...old, ...ids]));
  useEffect(() => {
    if (selectedEpisode) reveal(selectedEpisode);
    if (selectedGroup) reveal(selectedGroup);
  }, [selectedEpisode, selectedGroup]);
  useEffect(() => {
    if (!targetScene) return;
    for (const episode of episodes)
      for (const scene of episode.scenes) {
        if (scene.shots.some((shot) => shot.id === targetScene)) {
          reveal(episode.id, scene.id);
          setSearch("");
          requestAnimationFrame(() =>
            document
              .getElementById(`script-shot-${targetScene}`)
              ?.scrollIntoView({ block: "nearest" }),
          );
        }
      }
  }, [targetScene, episodes]);
  const query = search.trim().toLocaleLowerCase();
  const match = (text: string) => text.toLocaleLowerCase().includes(query);
  const visible = episodes.flatMap((episode) => {
    const all = !query || match(episode.title);
    const scenes = episode.scenes.flatMap((scene) => {
      const whole =
        all || match([scene.title, scene.location, scene.synopsis].join(" "));
      const shots = scene.shots.filter(
        (shot) => whole || match(`${shot.title} ${shot.heading} ${shot.text}`),
      );
      return whole || shots.length ? [{ ...scene, shots }] : [];
    });
    return all || scenes.length ? [{ ...episode, scenes }] : [];
  });
  function toggle(id: string) {
    setExpanded((old) => {
      const next = new Set(old);
      if (next.has(id)) next.delete(id);
      else next.add(id);
      return next;
    });
  }
  const arrow = (id: string, title: string) => (
    <button
      type="button"
      aria-label={`${expanded.has(id) ? "收起" : "展开"}${title}`}
      aria-expanded={!!query || expanded.has(id)}
      onClick={() => toggle(id)}
    >
      {query || expanded.has(id) ? (
        <ChevronDown size={14} />
      ) : (
        <ChevronRight size={14} />
      )}
    </button>
  );
  const remove = (label: string, action: () => void) =>
    !readOnly && (
      <button
        type="button"
        className="script-tree-delete"
        aria-label={label}
        title={label}
        disabled={busy}
        onClick={action}
      >
        <Trash2 size={15} />
      </button>
    );
  return (
    <>
      <label className="workspace-search">
        <Search size={16} />
        <input
          aria-label="搜索集、场景与镜头"
          placeholder="搜索集、场景与镜头…"
          value={search}
          onChange={(e) => setSearch(e.target.value)}
        />
      </label>
      <div className="visual-previs-scenes-heading">
        <h1>剧本目录</h1>
        {!readOnly && (
          <button
            className="creative-quiet"
            disabled={busy}
            onClick={() => {
              const id = onNewEpisode();
              if (id) {
                setSearch("");
                reveal(id);
              }
            }}
          >
            <Plus size={16} />
            新建集
          </button>
        )}
      </div>
      <div className="script-directory-list">
        {!visible.length && (
          <p className="creative-feedback">
            {query ? "没有匹配的集、场景或镜头" : "还没有分集剧本"}
          </p>
        )}
        {visible.map((episode) => (
          <div key={episode.id} className="script-tree-episode">
            <div className="script-tree-episode-heading">
              {arrow(episode.id, episode.title)}
              <button
                className="script-tree-select"
                disabled={busy}
                aria-current={
                  selectedEpisode === episode.id && !selectedGroup
                    ? "true"
                    : undefined
                }
                onClick={() => onSelect(episode.id)}
              >
                <Clapperboard size={16} />
                <span>{episode.title}</span>
                <small>
                  {episode.scenes.length} 场 ·{" "}
                  {episode.scenes.reduce((n, g) => n + g.shots.length, 0)} 镜
                </small>
              </button>
              {remove(`删除整集 ${episode.title}`, () => onDelete(episode.id))}
            </div>
            {(query || expanded.has(episode.id)) && (
              <ul className="script-tree-scenes">
                {episode.scenes.map((scene) => (
                  <li key={scene.id} className="script-tree-group">
                    <div className="script-tree-episode-heading">
                      {arrow(scene.id, scene.title)}
                      <button
                        className="script-tree-select"
                        disabled={busy}
                        aria-current={
                          selectedGroup === scene.id && !selectedScene
                            ? "true"
                            : undefined
                        }
                        onClick={() => onSelect(episode.id, scene.id)}
                      >
                        <Folder size={15} />
                        <span>{scene.title}</span>
                        <small>{scene.shots.length} 镜</small>
                      </button>
                      {remove(`删除场景 ${scene.title}`, () =>
                        onDelete(episode.id, scene.id),
                      )}
                    </div>
                    {(query || expanded.has(scene.id)) && (
                      <ul className="script-tree-scenes">
                        {scene.shots.map((shot) => (
                          <li key={shot.id} className="script-tree-scene-row">
                            <button
                              id={`script-shot-${shot.id}`}
                              className="script-tree-select"
                              disabled={busy}
                              aria-current={
                                selectedScene === shot.id ? "true" : undefined
                              }
                              onClick={() =>
                                onSelect(episode.id, scene.id, shot.id)
                              }
                            >
                              <FileText size={15} />
                              <span>{shot.title}</span>
                            </button>
                            {remove(`删除镜头 ${shot.title}`, () =>
                              onDelete(episode.id, scene.id, shot.id),
                            )}
                          </li>
                        ))}
                        {!readOnly && (
                          <li>
                            <button
                              disabled={busy}
                              onClick={() => onNewScene(episode.id, scene.id)}
                            >
                              <Plus size={15} />
                              新建镜头
                            </button>
                          </li>
                        )}
                      </ul>
                    )}
                  </li>
                ))}
                {!readOnly && (
                  <li>
                    <button
                      disabled={busy}
                      onClick={() => {
                        const id = onNewGroup(episode.id);
                        if (id) {
                          setSearch("");
                          reveal(episode.id, id);
                        }
                      }}
                    >
                      <Plus size={15} />
                      新建场景
                    </button>
                  </li>
                )}
              </ul>
            )}
          </div>
        ))}
      </div>
      <footer className="script-directory-footer">
        <span>{episodes.length} 集</span>
        <button
          className="creative-quiet"
          onClick={() => setExpanded(new Set())}
        >
          全部收起
        </button>
      </footer>
    </>
  );
}
