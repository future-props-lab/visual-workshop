import { createElement as h, useEffect, useState } from "react";
import {
  PanelsTopLeft,
  Workflow,
  Boxes,
  Settings2,
  Image,
  Video,
  FileText,
  RefreshCw,
  ExternalLink,
  Search,
} from "lucide-react";
import {
  ApplicationPicker,
  WorkshopConversation,
  interaction,
  awaitInteraction,
} from "./interaction-ui.js";
import { ModelPicker } from "./model-picker.js";
import { panelStyle } from "./panel-style.js";
import { ReferenceRail } from "./reference-rail.js";
const api = async (action: string, body?: any) => {
  const response = await fetch("/api/fpl-workshops?action=" + action, {
    method: body ? "POST" : "GET",
    headers: body ? { "Content-Type": "application/json" } : undefined,
    body: body ? JSON.stringify(body) : undefined,
  });
  const value = await response.json();
  if (!response.ok) throw Error(value.error || "操作失败");
  return value;
};
const icon = { size: 15, strokeWidth: 1.6 };
const kinds = { video: "视频项目", canvas: "画布项目", image: "图像项目" };
export function WorkshopPanel({ renderFactorySlot }: any) {
  const [tab, setTab] = useState(
    () => localStorage.getItem("fpl.panel.tab") || "协作",
  );
  const [data, setData] = useState<any>(),
    [error, setError] = useState(""),
    [busy, setBusy] = useState(false),
    [draft, setDraft] = useState<any>(),
    [notice, setNotice] = useState(""),
    [query, setQuery] = useState("");
  const load = async () => {
    setBusy(true);
    setError("");
    try {
      const value = await api("status");
      setData(value);
      setDraft(value.preferences);
    } catch (e: any) {
      setError(e.message);
    } finally {
      setBusy(false);
    }
  };
  useEffect(() => {
    void load();
  }, []);
  const choose = (value: string) => {
    localStorage.setItem("fpl.panel.tab", value);
    setTab(value);
    setNotice("");
  };
  const save = async () => {
    setBusy(true);
    setError("");
    try {
      const value = await api("preferences", {
        ...draft,
        revision: data.preferences.revision,
      });
      setData({ ...data, preferences: value });
      setDraft(value);
      setNotice("偏好已保存");
    } catch (e: any) {
      setError(e.message);
    } finally {
      setBusy(false);
    }
  };
  const wake = async (project_id?: string) => {
    setBusy(true);
    setError("");
    try {
      const value = await interaction("interaction-create", {
        kind: "wake",
        project_id,
      });
      await awaitInteraction(value, AbortSignal.timeout(15000));
      setNotice("应用已唤醒");
    } catch (e: any) {
      setError(e.message);
    } finally {
      setBusy(false);
    }
  };
  const projects = data?.projects?.items || data?.projects || [];
  const filtered = projects.filter((p: any) =>
    p.title.toLocaleLowerCase().includes(query.toLocaleLowerCase()),
  );
  const dirty =
    !!draft &&
    ["text", "image", "video"].some((k) => draft[k] !== data?.preferences?.[k]);
  function projectList() {
    return h(
      "div",
      {},
      h(
        "div",
        { className: "fpl-connection" },
        h(
          "div",
          { className: "fpl-title-row" },
          h(
            "span",
            { className: "fpl-app-icon" },
            h(Image, { size: 18, strokeWidth: 1.6 }),
          ),
          h(
            "div",
            {},
            h("strong", {}, "视觉创作工坊"),
            h(
              "div",
              { className: "fpl-status" },
              h("span", {
                className: "fpl-dot" + (data?.connected ? " connected" : ""),
              }),
              data?.connected
                ? "已连接 · 图像、视频与画布"
                : data?.connectionError || "检查连接中…",
            ),
          ),
        ),
        h(
          "button",
          { disabled: busy, onClick: load },
          h(RefreshCw, { size: 13, strokeWidth: 1.6 }),
          "重新检测",
        ),
      ),
      data?.connected
        ? h(
            "div",
            {},
            h(
              "div",
              { className: "fpl-project-toolbar" },
              h(
                "h3",
                {},
                "项目",
                h("span", { className: "fpl-count" }, projects.length),
              ),
              h(
                "label",
                { className: "fpl-search" },
                h(Search, { size: 13, strokeWidth: 1.6 }),
                h("input", {
                  "aria-label": "搜索项目",
                  placeholder: "搜索项目…",
                  value: query,
                  onChange: (e: any) => setQuery(e.target.value),
                }),
              ),
            ),
            h(
              "div",
              { className: "fpl-projects" },
              ...filtered.map((p: any) =>
                h(
                  "div",
                  { className: "fpl-project-row", key: p.id },
                  h(
                    "div",
                    { className: "fpl-project-main" },
                    h(p.kind === "video" ? Video : Boxes, icon),
                    h(
                      "span",
                      { className: "fpl-project-name", title: p.title },
                      p.title,
                    ),
                    h(
                      "span",
                      { className: "fpl-kind" },
                      (kinds as any)[p.kind] || "画布项目",
                    ),
                  ),
                  h(
                    "button",
                    {
                      className: "fpl-link",
                      disabled: busy,
                      onClick: () => wake(p.id),
                    },
                    "在应用中打开",
                    h(ExternalLink, { size: 12, strokeWidth: 1.6 }),
                  ),
                ),
              ),
              !filtered.length
                ? h(
                    "div",
                    { className: "fpl-empty" },
                    query ? "没有匹配的项目" : "暂无项目",
                  )
                : null,
            ),
          )
        : null,
    );
  }
  function settings() {
    return draft
      ? h(
          "div",
          { className: "fpl-settings" },
          h(
            "div",
            { className: "fpl-settings-heading" },
            h(Image, icon),
            "视觉创作工坊",
          ),
          ...(["text", "image", "video"] as const).map((kind) =>
            h(
              "div",
              { key: kind, className: "fpl-field" },
              h(
                "div",
                { className: "fpl-field-copy" },
                h(
                  "div",
                  { className: "fpl-field-name" },
                  h({ text: FileText, image: Image, video: Video }[kind], icon),
                  {
                    text: "文本与节点规划",
                    image: "图像生成",
                    video: "视频生成",
                  }[kind],
                ),
                h(
                  "p",
                  { className: "fpl-muted" },
                  kind === "text"
                    ? "剧本、提示词与节点内容"
                    : "使用视觉创作工坊的模型配置",
                ),
              ),
              h(ModelPicker, {
                label:
                  { text: "文本", image: "图像", video: "视频" }[kind] +
                  "默认模型",
                value: draft[kind] || "",
                disabled: busy,
                options: [
                  {
                    value: "",
                    label:
                      kind === "text" ? "DSH 当前会话模型" : "在生成时选择模型",
                    description:
                      kind === "text" ? "跟随当前对话" : "每次任务中单独指定",
                  },
                  ...(data.models || [])
                    .filter((m: any) => m.kind === kind)
                    .map((m: any) => ({
                      value: m.id,
                      label: m.label,
                      description: "视觉创作工坊",
                    })),
                ],
                onChange: (value: string) => {
                  setDraft({ ...draft, [kind]: value });
                  setNotice("");
                },
              }),
            ),
          ),
          h(
            "p",
            { className: "fpl-preference-note" },
            "任务中指定的模型优先于此处偏好。设置用于后续新任务。",
          ),
          h(
            "div",
            { className: "fpl-actions" },
            h(
              "button",
              {
                className: "fpl-primary",
                disabled: busy || !dirty,
                onClick: save,
              },
              "保存偏好",
            ),
            h("button", { onClick: load, disabled: busy }, "重新读取"),
            h(
              "span",
              { className: "fpl-muted", role: "status" },
              notice || (dirty ? "有未保存的修改" : ""),
            ),
          ),
        )
      : h(
          "p",
          { className: "fpl-muted" },
          data ? "请先连接视觉工坊，再读取模型配置。" : "正在读取配置…",
        );
  }
  return h(
    "section",
    { className: "fpl-panel" },
    h("style", {}, panelStyle),
    h(
      "header",
      { className: "fpl-header", "data-window-drag": "" },
      h(
        "div",
        { className: "fpl-header-inner" },
        h(
          "span",
          { className: "fpl-brand" },
          h(Boxes, { size: 17, strokeWidth: 1.6 }),
          "视觉创作工坊",
        ),
        h(
          "nav",
          {
            className: "fpl-tabs",
            "aria-label": "工坊页面",
            "data-window-drag-exclude": "",
          },
          ...["协作", "工坊", "设置"].map((t) =>
            h(
              "button",
              { key: t, "aria-selected": tab === t, onClick: () => choose(t) },
              h(
                ({ 协作: Workflow, 工坊: Boxes, 设置: Settings2 } as any)[t],
                icon,
              ),
              t,
            ),
          ),
        ),
      ),
    ),
    tab === "协作"
      ? h(
          WorkshopConversation.Provider,
          { value: true },
          h(
            "div",
            { className: "fpl-chat" },
            h(
              "aside",
              { className: "fpl-context" },
              h("span", { className: "fpl-pill" }, "视觉创作工坊"),
              h(
                "span",
                { className: "fpl-muted" },
                data?.connected
                  ? "已连接 · 可从应用选取项目对象"
                  : "请先启动并连接视觉工坊",
              ),
              h(
                "button",
                { disabled: busy, onClick: () => wake() },
                "唤醒应用",
              ),
              h("button", { onClick: () => choose("工坊") }, "管理工坊"),
            ),
            error
              ? h("p", { role: "alert", className: "fpl-error" }, error)
              : null,
            renderFactorySlot("conversation.content", {
              variant: "embedded",
              phase: "active",
              hero: false,
            }),
          ),
        )
      : h(
          "div",
          { className: "fpl-body" },
          h(
            "div",
            { className: "fpl-page-heading" },
            h("h2", {}, tab === "工坊" ? "本机工坊" : "工坊执行偏好"),
            h(
              "p",
              { className: "fpl-muted" },
              tab === "工坊"
                ? "查看视觉创作项目与可用能力。"
                : "为新建节点与生成任务选择默认模型。",
            ),
          ),
          error
            ? h("p", { role: "alert", className: "fpl-error" }, error)
            : null,
          tab === "工坊" ? projectList() : settings(),
        ),
  );
}
export function installPanel(ctx: any) {
  ctx.slots.inject("conversation.input.overlay", () =>
    ctx.slots.register(
      {
        name: "conversation.input.overlay",
        id: "fpl-reference-rail",
        order: 10,
      },
      ReferenceRail,
    ),
  );
  ctx.slots.inject("conversation.input.left", () =>
    ctx.slots.register(
      { name: "conversation.input.left", id: "fpl-select-object", order: 20 },
      ApplicationPicker,
    ),
  );
  ctx.slots.inject("main", () =>
    ctx.slots.register({ name: "main", key: "fpl-workshops" }, WorkshopPanel),
  );
  ctx.slots.inject("sidebar.panellist", () =>
    ctx.slots.register(
      {
        name: "sidebar.panellist",
        id: "fpl-workshops",
        order: 5,
        label: "视觉创作工坊",
      },
      ({ className }: any) =>
        h(PanelsTopLeft, {
          className,
          size: 16,
          strokeWidth: 1.6,
          style: { width: 16, height: 16, flexShrink: 0 },
          "aria-hidden": true,
        }),
    ),
  );
}
