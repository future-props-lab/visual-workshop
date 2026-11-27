import { useRef, useState } from "react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import * as Menu from "@radix-ui/react-dropdown-menu";
import * as Dialog from "@radix-ui/react-dialog";
import {
  ArrowRight,
  FolderOpen,
  Layers,
  MoreHorizontal,
  Pencil,
  Plus,
  Sparkles,
  X,
} from "lucide-react";
import type { CoreHomeProps } from "@fpl/core-ui";
import { AccountAccessProvider } from "@platform/auth/AccountAccess";
import { ApiError } from "@platform/api/client";
import {
  createVisualWorkshopProject,
  getVisualWorkshopProjects,
  patchVisualWorkshopProject,
  type VisualWorkshopProject,
} from "../api";
import { visualWorkshopPath } from "../paths";
import { visualWorkshopQueryKeys } from "../queryKeys";
import { ProjectCoverPreview } from "@shared/ui/project-library/ProjectCoverPreview";
import {
  prependProject,
  upsertProject,
  type ProjectCollection,
} from "@shared/ui/project-library/projectCollection";
import { relativeTime } from "@shared/lib/date";
import collage from "./assets/creative-collage.png";
import ground from "./assets/creative-ground.png";
import "./visual-home.css";

function openPage(page: string, id?: string) {
  const path = visualWorkshopPath(page, id);
  if (path) window.location.assign(path);
}

function HomeContent({ mascot, account }: CoreHomeProps) {
  const client = useQueryClient();
  const writable = account.permissions.includes("content.write");
  const [notice, setNotice] = useState("");
  const [rename, setRename] = useState<VisualWorkshopProject | null>(null);
  const [title, setTitle] = useState("");
  const [renameError, setRenameError] = useState("");
  const menuButtons = useRef(new Map<string, HTMLButtonElement>());
  const renameSource = useRef<string | null>(null);
  const projects = useQuery({
    queryKey: visualWorkshopQueryKeys.projects,
    queryFn: getVisualWorkshopProjects,
    refetchOnMount: "always",
  });
  const create = useMutation({
    mutationFn: () => createVisualWorkshopProject("未命名项目", "canvas"),
    onSuccess: (project) => {
      client.setQueryData<ProjectCollection<VisualWorkshopProject>>(
        visualWorkshopQueryKeys.projects,
        (current) => prependProject(current, project),
      );
      openPage("visual-workshop-canvas", project.id);
    },
    onError: (error) =>
      setNotice(error instanceof Error ? error.message : "创建失败，请重试。"),
  });
  const patch = useMutation({
    mutationFn: ({
      project,
      nextTitle,
    }: {
      project: VisualWorkshopProject;
      nextTitle: string;
    }) => patchVisualWorkshopProject(project, { title: nextTitle }),
    onSuccess: (project) => {
      client.setQueryData<ProjectCollection<VisualWorkshopProject>>(
        visualWorkshopQueryKeys.projects,
        (current) => upsertProject(current, project),
      );
      setRename(null);
    },
    onError: (error) => {
      setRenameError(
        error instanceof ApiError && error.problem.code === "revision_conflict"
          ? "项目已在其他页面更新。请关闭后重新打开重命名，输入的名称仍保留在此。"
          : error instanceof Error
            ? error.message
            : "保存失败，请重试。",
      );
      void client.invalidateQueries({
        queryKey: visualWorkshopQueryKeys.projects,
      });
    },
  });
  const recent = [...(projects.data?.items ?? [])]
    .sort(
      (a, b) =>
        b.updated_at.localeCompare(a.updated_at) || a.id.localeCompare(b.id),
    )
    .slice(0, 3);
  const startRename = (project: VisualWorkshopProject) => {
    renameSource.current = project.id;
    setRename(project);
    setTitle(project.title);
    setRenameError("");
  };

  return (
    <section className="visual-home" aria-label="视觉创作工坊首页">
      <header className="visual-home__heading">
        <h1>
          <span className="visual-home__mark">
            <Sparkles aria-hidden />
          </span>
          视觉创作工坊
        </h1>
        <nav aria-label="创作工具">
          <a href={visualWorkshopPath("visual-workshop-card-library")}>
            <Layers aria-hidden />
            设定库
          </a>
          <a href={visualWorkshopPath("visual-workshop-tasks")}>
            <Sparkles aria-hidden />
            生成任务
          </a>
        </nav>
      </header>
      <div className="visual-home__hero">
        <div className="visual-home__intro">
          <h2>
            灵感，在这里
            <br />
            连成世界。
          </h2>
          <span className="visual-home__stroke" aria-hidden />
          <p>角色、场景、故事，都在同一张画布。</p>
          {writable ? (
            <button
              className="visual-home__primary"
              disabled={create.isPending}
              onClick={() => {
                setNotice("");
                create.mutate();
              }}
            >
              <Plus aria-hidden />
              {create.isPending ? "正在创建…" : "新建项目"}
            </button>
          ) : (
            <a
              className="visual-home__primary"
              href={visualWorkshopPath("visual-workshop-projects")}
            >
              <FolderOpen aria-hidden />
              浏览项目
            </a>
          )}
        </div>
        <div className="visual-home__composition">
          <img
            className="visual-home__ground"
            src={ground}
            width="1672"
            height="941"
            alt=""
            aria-hidden
          />
          <img
            className="visual-home__collage"
            src={collage}
            width="1672"
            height="941"
            alt="角色设定、云海场景与雨夜列车的创作画板拼贴"
            fetchPriority="high"
          />
          <div className="visual-home__mascot">{mascot}</div>
        </div>
      </div>
      {notice && (
        <div className="visual-home__notice" role="alert">
          <span>{notice}</span>
          <button aria-label="关闭提示" onClick={() => setNotice("")}>
            <X />
          </button>
        </div>
      )}
      <section
        className="visual-home__recent"
        aria-labelledby="visual-home-recent"
      >
        <div className="visual-home__section-heading">
          <h2 id="visual-home-recent">最近项目</h2>
          <a href={visualWorkshopPath("visual-workshop-projects")}>
            全部项目
            <ArrowRight aria-hidden />
          </a>
        </div>
        {projects.isError && (
          <div className="visual-home__notice" role="alert">
            <span>项目暂时无法读取</span>
            <button onClick={() => void projects.refetch()}>重新加载</button>
          </div>
        )}
        {projects.isPending ? (
          <div
            className="visual-home__grid"
            aria-label="正在读取最近项目"
            aria-busy="true"
          >
            {[0, 1, 2].map((key) => (
              <div className="visual-home__skeleton" key={key} />
            ))}
          </div>
        ) : recent.length ? (
          <div className="visual-home__grid">
            {recent.map((project) => (
              <article className="visual-home__project" key={project.id}>
                <button
                  className="visual-home__cover"
                  aria-label={`打开 ${project.title}`}
                  onClick={() => openPage("visual-workshop-canvas", project.id)}
                >
                  <ProjectCoverPreview
                    namespace="canvas"
                    projectId={project.id}
                    title={project.title}
                    preview={project.preview}
                  />
                </button>
                <div className="visual-home__project-copy">
                  <div>
                    <h3>
                      <a
                        href={visualWorkshopPath(
                          "visual-workshop-canvas",
                          project.id,
                        )}
                      >
                        {project.title}
                      </a>
                    </h3>
                    <time dateTime={project.updated_at}>
                      {relativeTime(project.updated_at)}
                    </time>
                  </div>
                  <Menu.Root>
                    <Menu.Trigger asChild>
                      <button
                        ref={(element) => {
                          if (element)
                            menuButtons.current.set(project.id, element);
                          else menuButtons.current.delete(project.id);
                        }}
                        className="visual-home__more"
                        aria-label={`${project.title}的操作`}
                      >
                        <MoreHorizontal aria-hidden />
                      </button>
                    </Menu.Trigger>
                    <Menu.Portal>
                      <Menu.Content
                        className="visual-home-menu"
                        align="end"
                        sideOffset={6}
                        collisionPadding={12}
                      >
                        <Menu.Item
                          onSelect={() =>
                            openPage("visual-workshop-canvas", project.id)
                          }
                        >
                          <FolderOpen />
                          打开画布
                        </Menu.Item>
                        <Menu.Item
                          onSelect={() =>
                            openPage("visual-workshop-assets", project.id)
                          }
                        >
                          <Layers />
                          项目素材
                        </Menu.Item>
                        {writable && (
                          <Menu.Item onSelect={() => startRename(project)}>
                            <Pencil />
                            重命名
                          </Menu.Item>
                        )}
                      </Menu.Content>
                    </Menu.Portal>
                  </Menu.Root>
                </div>
              </article>
            ))}
          </div>
        ) : (
          !projects.isError && (
            <div className="visual-home__empty">
              <FolderOpen aria-hidden />
              <h3>你的第一个世界，从这里开始</h3>
              <p>
                {writable
                  ? "新建一个项目，把灵感放进画布。"
                  : "这里会展示你可以访问的创作项目。"}
              </p>
            </div>
          )
        )}
      </section>
      <Dialog.Root
        open={!!rename}
        onOpenChange={(open) => {
          if (!open && !patch.isPending) setRename(null);
        }}
      >
        <Dialog.Portal>
          <Dialog.Overlay className="visual-home-dialog-overlay" />
          <Dialog.Content
            className="visual-home-dialog"
            onCloseAutoFocus={(event) => {
              event.preventDefault();
              if (renameSource.current)
                menuButtons.current.get(renameSource.current)?.focus();
            }}
            onEscapeKeyDown={(event) => {
              if (patch.isPending) event.preventDefault();
            }}
            onInteractOutside={(event) => {
              if (patch.isPending) event.preventDefault();
            }}
          >
            <Dialog.Title>重命名项目</Dialog.Title>
            <Dialog.Description>
              为这个创作项目起一个新名称。
            </Dialog.Description>
            <form
              onSubmit={(event) => {
                event.preventDefault();
                if (rename && title.trim() && writable && !patch.isPending)
                  patch.mutate({ project: rename, nextTitle: title.trim() });
              }}
            >
              <label>
                项目名称
                <input
                  autoFocus
                  required
                  maxLength={120}
                  value={title}
                  onChange={(event) => setTitle(event.target.value)}
                />
              </label>
              {renameError && <p role="alert">{renameError}</p>}
              <footer>
                <Dialog.Close asChild>
                  <button type="button" disabled={patch.isPending}>
                    取消
                  </button>
                </Dialog.Close>
                <button
                  className="visual-home__primary"
                  disabled={patch.isPending || !title.trim()}
                >
                  {patch.isPending ? "正在保存…" : "保存名称"}
                </button>
              </footer>
            </form>
          </Dialog.Content>
        </Dialog.Portal>
      </Dialog.Root>
    </section>
  );
}

export default function VisualWorkshopHome(props: CoreHomeProps) {
  return (
    <AccountAccessProvider
      userId={props.account.id}
      permissions={props.account.permissions}
    >
      <HomeContent {...props} />
    </AccountAccessProvider>
  );
}
