import type { ReactNode } from "react";
import { LoadingState } from "@shared/ui/LoadingState";
import { useTransferProgress } from "@fpl/transfer/react";
import { TransferFeedback } from "@shared/ui/TransferFeedback";
import { ProjectCertification } from "@features/accounts";
import { useState } from "react";
import {
  Copy,
  FolderOpen,
  Maximize2,
  Pencil,
  Plus,
  Search,
  Trash2,
  X,
} from "lucide-react";
import { ApiError } from "@platform/api/client";
import {
  ProjectCreateRecovery,
  ProjectEditorDialog,
  ProjectSnapshotCardActions,
  ProjectSnapshotImportButton,
  useProjectLibraryController,
} from "@fpl/project-library/management";
import { visualProjectCreation } from "./projectCreation";
import { ProjectLibraryCard } from "@shared/ui/project-library/cards";
import { LoadingScene } from "@shared/ui/LoadingScene";
import { useAccountId } from "@platform/auth/AccountAccess";
import {
  WorkshopAppChrome,
  WorkshopSearch,
} from "@shared/ui/WorkshopAppChrome";
import {
  exportVisualWorkshopProjectSnapshot,
  getVisualWorkshopProjects,
  importVisualWorkshopProjectSnapshot,
  patchVisualWorkshopProject,
  type VisualWorkshopProject,
} from "@features/visual-workshop/api";
import { visualWorkshopQueryKeys } from "@features/visual-workshop/queryKeys";
import "@features/visual-workshop/visual-workshop.css";
import { useProjectCopy } from "./useProjectCopy";
import { ProjectDeletionDialog } from "./ProjectDeletionDialog";

function errorMessage(error: unknown) {
  if (error instanceof ApiError && error.problem.code === "revision_conflict")
    return "项目已在其他页面更新，列表已重新加载。";
  return error instanceof Error ? error.message : "操作失败，请稍后重试。";
}

export function VisualWorkshopProjectsPage({
  utilities,
  onOpenProject = () => undefined,
  onOpenAssets = () => undefined,
}: {
  utilities?: ReactNode;
  onOpenProject?: (projectId: string) => void;
  onOpenAssets?: (projectId: string) => void;
}) {
  const { run: runTransfer, progress: activeTransferProgress } =
    useTransferProgress();

  const owner = useAccountId();
  const [query, setQuery] = useState("");
  const {
    projectsQuery,
    editorProps,
    editor,
    setEditor,
    notice,
    setNotice,
    createMutation,
    importMutation,
    exportMutation,
  } = useProjectLibraryController<VisualWorkshopProject>({
    owner,
    isConflict: (error) =>
      error instanceof ApiError && error.problem.code === "revision_conflict",
    queryKey: visualWorkshopQueryKeys.projects,
    listProjects: getVisualWorkshopProjects,
    createProject: visualProjectCreation,
    renameProject: (project, title) =>
      patchVisualWorkshopProject(project, { title }),
    importSnapshot: importVisualWorkshopProjectSnapshot,
    exportSnapshot: (project) =>
      runTransfer((onProgress) =>
        exportVisualWorkshopProjectSnapshot(project.id, { onProgress }),
      ),
    onOpenProject,
    errorMessage,
  });
  const copyMutation = useProjectCopy(owner, setNotice, () => setQuery(""));
  const search = query.trim().toLocaleLowerCase("zh-CN");
  const filtered = (projectsQuery.data?.items ?? []).filter((project) =>
    project.title.toLocaleLowerCase("zh-CN").includes(search),
  );

  return (
    <section className="workshop-page workshop-projects-page">
      <TransferFeedback progress={activeTransferProgress} />

      <WorkshopAppChrome
        utilities={utilities}
        showThemeToggle={false}
        title="我的创作项目"
        actions={
          <>
            <WorkshopSearch
              label="搜索项目"
              placeholder="搜索项目名称…"
              value={query}
              onChange={setQuery}
            />
            <ProjectSnapshotImportButton
              loading={<LoadingScene />}
              pending={importMutation.isPending}
              onImport={(file) => importMutation.mutate(file)}
            />
            <button
              className="workshop-primary"
              disabled={createMutation.isPending || createMutation.needsReview}
              onClick={() => createMutation.mutate()}
            >
              <Plus aria-hidden />
              {createMutation.isPending ? "正在创建…" : "新建项目"}
            </button>
          </>
        }
      />
      <ProjectCreateRecovery create={createMutation} />
      {notice ? (
        <div className="workshop-notice" role="status">
          {notice}
          <button aria-label="关闭提示" onClick={() => setNotice("")}>
            <X aria-hidden />
          </button>
        </div>
      ) : null}
      {projectsQuery.isLoading ? (
        <div className="workshop-state">
          <LoadingState label="正在读取项目" variant="inline" />
        </div>
      ) : projectsQuery.isError ? (
        <div className="workshop-state">
          <strong>项目暂时无法读取</strong>
          <button onClick={() => void projectsQuery.refetch()}>重新加载</button>
        </div>
      ) : filtered.length ? (
        <div className="workshop-project-grid">
          {filtered.map((project) => (
            <ProjectLibraryCard
              key={project.id}
              project={{
                id: project.id,
                title: project.title,
                updated_at: project.updated_at,
                preview: project.preview,
              }}
              metadata={
                project.is_official ? (
                  <span className="workshop-status completed">官方作品</span>
                ) : undefined
              }
              cover="canvas"
              coverTitle="创作画布"
              onOpen={() => onOpenProject(project.id)}
            >
              <div className="workshop-project-primary-actions">
                <button onClick={() => onOpenProject(project.id)}>
                  <Maximize2 aria-hidden />
                  画布
                </button>
                <button
                  aria-label="素材库"
                  onClick={() => onOpenAssets(project.id)}
                >
                  <FolderOpen aria-hidden />
                  素材
                </button>
              </div>
              <div className="workshop-project-secondary-actions">
                <ProjectCertification
                  kind="visual"
                  project={project}
                  queryKey={visualWorkshopQueryKeys.projects}
                />
                <ProjectSnapshotCardActions
                  project={project}
                  loading={<LoadingScene />}
                  exportSnapshot={exportMutation}
                />
                <button
                  type="button"
                  aria-label={
                    copyMutation.variables?.id === project.id
                      ? `正在复制“${project.title}”的设计`
                      : `复制“${project.title}”项目设计`
                  }
                  title={
                    copyMutation.variables?.id === project.id
                      ? "正在复制项目设计…"
                      : "复制项目设计（不含产出）"
                  }
                  aria-busy={copyMutation.variables?.id === project.id}
                  disabled={copyMutation.isPending}
                  onClick={() => copyMutation.mutate(project)}
                >
                  {copyMutation.variables?.id === project.id ? (
                    <LoadingScene />
                  ) : (
                    <Copy aria-hidden />
                  )}
                </button>
                <button
                  aria-label="重命名"
                  title="重命名"
                  onClick={() =>
                    setEditor({
                      mode: "rename",
                      project,
                      title: project.title,
                    })
                  }
                >
                  <Pencil aria-hidden />
                </button>
                <button
                  className="danger"
                  aria-label="删除"
                  title="删除"
                  onClick={() => setEditor({ mode: "delete", project })}
                >
                  <Trash2 aria-hidden />
                </button>
              </div>
            </ProjectLibraryCard>
          ))}
        </div>
      ) : (projectsQuery.data?.items.length ?? 0) === 0 ? (
        <div className="workshop-state workshop-empty">
          <span className="workshop-empty-icon">
            <Plus aria-hidden />
          </span>
          <strong>还没有创作项目</strong>
          <p>新建后将直接进入画布。</p>
          <button
            className="workshop-primary"
            disabled={createMutation.isPending || createMutation.needsReview}
            onClick={() => createMutation.mutate()}
          >
            <Plus aria-hidden />
            新建第一个项目
          </button>
        </div>
      ) : (
        <div className="workshop-state">
          <Search aria-hidden />
          <strong>没有找到匹配的项目</strong>
        </div>
      )}
      {editor?.mode === "delete" ? (
        <ProjectDeletionDialog
          key={JSON.stringify([owner, editor.project.id])}
          project={editor.project}
          onCancel={() => setEditor(null)}
          onDeleted={(message) => {
            setEditor(null);
            if (message) setNotice(message);
          }}
        />
      ) : editorProps ? (
        <ProjectEditorDialog {...editorProps} noun="项目" />
      ) : null}
    </section>
  );
}
