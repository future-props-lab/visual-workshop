from __future__ import annotations

from collections import deque
from uuid import UUID
from typing import Annotated, Literal

from pydantic import BaseModel, Field, field_validator, model_validator

from fpl_visual.workshop.schemas.prompts import VisualPromptDraft, VisualVideoPromptVersion
from fpl_visual.contracts.asset_library.files import (
    VisualAssetFolderCreateIn,
    VisualAssetFolderListOut,
    VisualAssetFolderOut,
    VisualAssetFolderPatchIn,
    VisualAssetListOut,
    VisualAssetOut,
    VisualAssetPatchIn,
    VisualAssetReferenceCreateIn,
    VisualAssetReferencePatchIn,
)
from fpl_visual.contracts.asset_library.project_snapshots import ProjectSnapshotImportWarning
from fpl_visual.contracts.model_service.generation_tasks import (
    AudioGenerationTaskCreateIn,
    GenerationTaskCreateIn,
    ImageGenerationTaskCreateIn,
    VideoGenerationTaskCreateIn,
)
from fpl_visual.contracts.model_service.task_execution import TaskExecutionInfo
from fpl_visual.contracts.model_service.workflow_video import WorkflowVideoParameters
from fpl_visual.runtime.project_preview import ProjectPreview

GenerationTaskStatus = Literal[
    "queued", "submitting", "pending", "processing", "completed", "failed", "cancelled"
]

__all__ = [
    "AudioGenerationTaskCreateIn",
    "GenerationTaskCreateIn",
    "GenerationTaskStatus",
    "ImageGenerationTaskCreateIn",
    "VideoGenerationTaskCreateIn",
    "VisualAssetFolderCreateIn",
    "VisualAssetFolderListOut",
    "VisualAssetFolderOut",
    "VisualAssetFolderPatchIn",
    "VisualAssetListOut",
    "VisualAssetOut",
    "VisualAssetPatchIn",
    "VisualAssetReferenceCreateIn",
    "VisualAssetReferencePatchIn",
]

VisualWorkshopProjectKind = Literal["image", "video", "canvas"]
VisualWorkshopProjectStatus = Literal["draft", "completed"]
VisualCanvasNodeKind = Literal["text", "image", "video", "audio"]


def _clean_title(value: str) -> str:
    cleaned = value.strip()
    if not cleaned:
        raise ValueError("项目名称不能为空")
    return cleaned


def _clean_prompt_reference_names(value: dict[str, str]) -> dict[str, str]:
    cleaned: dict[str, str] = {}
    for asset_id, name in value.items():
        clean_id = asset_id.strip()
        clean_name = name.strip()
        if not clean_id or len(clean_id) > 128:
            raise ValueError("参考素材 ID 无效")
        if not clean_name or len(clean_name) > 255:
            raise ValueError("参考素材名称无效")
        cleaned[clean_id] = clean_name
    return cleaned


class VisualWorkshopProjectOut(BaseModel):
    preview: ProjectPreview | None = None
    is_official: bool = False
    id: str
    title: str
    kind: VisualWorkshopProjectKind
    status: VisualWorkshopProjectStatus
    revision: int
    created_at: str
    updated_at: str


class VisualWorkshopProjectListOut(BaseModel):
    items: list[VisualWorkshopProjectOut]


class VisualProjectDesignWarning(BaseModel):
    code: Literal["design_bindings_follow_nodes"]
    field: str
    message: str


class VisualProjectSnapshotImportOut(BaseModel):
    project: VisualWorkshopProjectOut
    warnings: list[ProjectSnapshotImportWarning | VisualProjectDesignWarning] = Field(default_factory=list)


class VisualProjectCopyIn(BaseModel):
    request_id: UUID


class VisualProjectCopyOut(VisualProjectSnapshotImportOut):
    copy_scope: Literal["full", "design-v1"]


class VisualWorkshopProjectCreateIn(BaseModel):
    title: str = Field(min_length=1, max_length=120)
    kind: VisualWorkshopProjectKind

    @field_validator("title")
    @classmethod
    def title_is_not_blank(cls, value: str) -> str:
        return _clean_title(value)


class VisualWorkshopProjectPatchIn(BaseModel):
    expected_revision: int = Field(ge=0)
    title: str | None = Field(default=None, min_length=1, max_length=120)
    kind: VisualWorkshopProjectKind | None = None
    status: VisualWorkshopProjectStatus | None = None

    @field_validator("title")
    @classmethod
    def title_is_not_blank(cls, value: str | None) -> str | None:
        return _clean_title(value) if value is not None else None

    @model_validator(mode="after")
    def has_change(self) -> VisualWorkshopProjectPatchIn:
        if self.title is None and self.kind is None and self.status is None:
            raise ValueError("至少需要提供一个修改字段")
        return self


class VisualCanvasPosition(BaseModel):
    x: float = Field(ge=-1_000_000, le=1_000_000)
    y: float = Field(ge=-1_000_000, le=1_000_000)


class VisualCanvasImageGenerationDraft(VisualPromptDraft):
    model_id: str | None = None
    size: str = Field(default="1024x1024", min_length=1, max_length=32)
    seed: int | None = Field(default=None, ge=0)
    image_count: int = Field(default=1, ge=1, le=4)
    grid_size: Literal[1, 4, 9] | None = None
    grid_output: Literal["nodes", "composite"] | None = None
    reference_asset_id: str | None = None
    reference_asset_ids: list[str] = Field(default_factory=list, max_length=14)
    prompt_reference_names: dict[str, str] = Field(default_factory=dict, max_length=16)

    @field_validator("prompt_reference_names")
    @classmethod
    def clean_prompt_reference_names(cls, value: dict[str, str]) -> dict[str, str]:
        return _clean_prompt_reference_names(value)


class VisualDesignReference(BaseModel):
    card_id: str = Field(min_length=1, max_length=64)
    card_revision: int = Field(ge=0)
    asset_id: str = Field(min_length=1, max_length=64)
    title: str = Field(min_length=1, max_length=120)


class VisualCanvasVideoGenerationDraft(VisualPromptDraft):
    version_type = VisualVideoPromptVersion
    prompt_versions: list[VisualVideoPromptVersion] = Field(
        default_factory=list, min_length=1, max_length=20
    )
    prompt: str = Field(default="", max_length=20000)
    model_id: str | None = None
    mode: Literal["text", "image", "frames", "reference"] = "text"
    duration: int = Field(default=5, ge=-1, le=30)
    resolution: Literal["480p", "720p", "1080p", "4k", "768p", "960p", "464x832", "832x464"] = (
        "720p"
    )
    ratio: Literal["16:9", "9:16", "4:3", "3:4", "1:1", "21:9", "adaptive"] = "16:9"
    watermark: bool = True
    generate_audio: bool = False
    first_frame_asset_id: str | None = None
    last_frame_asset_id: str | None = None
    reference_asset_ids: list[str] = Field(default_factory=list, max_length=30)
    design_references: list[VisualDesignReference] = Field(default_factory=list, max_length=30)
    # None identifies legacy comma-separated targets; {} explicitly clears bindings.
    reference_subjects: dict[str, str] | None = Field(default=None, max_length=60)
    reference_order: list[str] | None = Field(default=None, max_length=60)
    audio_asset_ids: list[str] = Field(default_factory=list, max_length=10)
    video_asset_ids: list[str] = Field(default_factory=list, max_length=10)
    workflow_parameters: WorkflowVideoParameters | None = None
    prompt_reference_names: dict[str, str] = Field(default_factory=dict, max_length=50)

    @field_validator("reference_subjects")
    @classmethod
    def valid_reference_subjects(cls, value: dict[str, str] | None):
        from fpl_visual.workshop.reference_subjects import clean_subjects

        return clean_subjects(value)

    @field_validator("reference_order")
    @classmethod
    def valid_reference_order(cls, value: list[str] | None):
        from fpl_visual.workshop.reference_subjects import clean_subjects

        if value is not None:
            if len(value) != len(set(value)):
                raise ValueError("参考顺序不能重复")
            clean_subjects(dict.fromkeys(value, "image"))
        return value

    @field_validator("prompt_reference_names")
    @classmethod
    def clean_prompt_reference_names(cls, value: dict[str, str]) -> dict[str, str]:
        return _clean_prompt_reference_names(value)

    @model_validator(mode="after")
    def references_are_unique(self) -> VisualCanvasVideoGenerationDraft:
        for values in (
            self.reference_asset_ids,
            self.audio_asset_ids,
            self.video_asset_ids,
        ):
            if len(values) != len(set(values)):
                raise ValueError("同类参考素材不能重复")
        design_assets = [ref.asset_id for ref in self.design_references]
        if len(design_assets) != len(set(design_assets)) or not set(design_assets).issubset(
            self.reference_asset_ids
        ):
            raise ValueError("设定参考必须对应当前镜头的唯一参考图")
        if (
            self.first_frame_asset_id is not None
            and self.first_frame_asset_id == self.last_frame_asset_id
        ):
            raise ValueError("首帧和尾帧不能使用同一素材")
        return self


class VisualCanvasAudioGenerationDraft(VisualPromptDraft):
    model_id: str | None = None
    mode: Literal["music", "sfx"] = "music"
    theme: str = Field(default="", max_length=500)
    style: str = Field(default="", max_length=500)
    duration: int | None = Field(default=None, ge=1, le=600)
    smart_duration: bool = True
    prompt_influence: float = Field(default=0.5, ge=0, le=1)
    output_format: Literal["mp3", "wav"] = "mp3"
    reference_asset_ids: list[str] = Field(default_factory=list, max_length=3)

    @field_validator("reference_asset_ids")
    @classmethod
    def reference_assets_are_unique(cls, values: list[str]) -> list[str]:
        if len(values) != len(set(values)):
            raise ValueError("音频参考素材不能重复")
        return values


class VisualCanvasNodeBase(BaseModel):
    id: str = Field(min_length=1, max_length=64)
    title: str = Field(min_length=1, max_length=120)
    position: VisualCanvasPosition
    category_id: str | None = None
    group: str | None = Field(default=None, max_length=120)
    tags: list[str] = Field(default_factory=list, max_length=20)
    approved: bool = Field(
        default_factory=bool,
        strict=True,
        description="人工确认节点当前结果已通过，省略时默认未通过",
    )
    output_sequence: int | None = Field(default=None, ge=0)
    final_output_id: str | None = None
    final_version: int | None = None

    @field_validator("id", "title")
    @classmethod
    def node_strings_are_not_blank(cls, value: str) -> str:
        cleaned = value.strip()
        if not cleaned:
            raise ValueError("节点标识和标题不能为空")
        return cleaned


class VisualCanvasTextNode(VisualCanvasNodeBase):
    kind: Literal["text"]
    text: str = Field(default="", max_length=20_000)


class VisualCanvasImageNode(VisualCanvasNodeBase):
    kind: Literal["image"]
    design_card_id: str | None = Field(default=None, max_length=64)
    design_card_revision: int | None = Field(default=None, ge=0)
    asset_id: str | None = None
    generation_task_id: str | None = None
    generation_batch_id: str | None = None
    generation_draft: VisualCanvasImageGenerationDraft | None = None


class VisualCanvasVideoNode(VisualCanvasNodeBase):
    kind: Literal["video"]
    asset_id: str | None = None
    generation_task_id: str | None = None
    generation_draft: VisualCanvasVideoGenerationDraft | None = None


class VisualCanvasAudioNode(VisualCanvasNodeBase):
    kind: Literal["audio"]
    asset_id: str | None = None
    generation_task_id: str | None = None
    generation_draft: VisualCanvasAudioGenerationDraft | None = None


VisualCanvasNode = Annotated[
    VisualCanvasTextNode | VisualCanvasImageNode | VisualCanvasVideoNode | VisualCanvasAudioNode,
    Field(discriminator="kind"),
]


class VisualCanvasEdge(BaseModel):
    id: str = Field(min_length=1, max_length=64)
    source_node_id: str = Field(min_length=1, max_length=64)
    target_node_id: str = Field(min_length=1, max_length=64)
    binding: Literal["final", "fixed"] = "final"
    output_id: str | None = None
    purpose: Literal["reference", "context", "first_frame", "last_frame"] = "reference"

    @model_validator(mode="after")
    def binding_is_complete(self) -> VisualCanvasEdge:
        if (self.binding == "fixed") != (self.output_id is not None):
            raise ValueError("固定引用必须指定输出版本，跟随引用不能指定版本")
        return self

    @field_validator("id", "source_node_id", "target_node_id")
    @classmethod
    def edge_strings_are_not_blank(cls, value: str) -> str:
        cleaned = value.strip()
        if not cleaned:
            raise ValueError("连线标识和节点标识不能为空")
        return cleaned


def _validate_canvas_edges(nodes: list[VisualCanvasNode], edges: list[VisualCanvasEdge]) -> None:
    node_by_id = {node.id: node for node in nodes}
    edge_ids = [edge.id for edge in edges]
    if len(edge_ids) != len(set(edge_ids)):
        raise ValueError("画布连线 ID 不能重复")

    pairs: set[tuple[str, str]] = set()
    outgoing: dict[str, list[str]] = {node_id: [] for node_id in node_by_id}
    for edge in edges:
        source = node_by_id.get(edge.source_node_id)
        target = node_by_id.get(edge.target_node_id)
        if source is None or target is None:
            raise ValueError("连线引用的节点不存在")
        if source.id == target.id:
            raise ValueError("节点不能连接到自身")
        pair = (source.id, target.id)
        if pair in pairs:
            raise ValueError("相同节点之间不能重复连线")
        pairs.add(pair)
        if target.kind == "text" and source.kind != "text":
            raise ValueError("文本节点只能接收文本上下文")
        if target.kind == "image" and source.kind not in {"image", "text"}:
            raise ValueError("图片节点只能接收图片素材")
        if target.kind == "audio":
            if source.kind not in {"audio", "text"}:
                raise ValueError("音频节点只能接收音频素材")
            if (
                source.kind != "text"
                and target.generation_draft
                and target.generation_draft.mode == "sfx"
            ):
                raise ValueError("音效生成不接收上游素材")
        outgoing[source.id].append(target.id)

    # Iterative topological traversal also handles a maximum-size dependency chain.
    incoming = {node_id: 0 for node_id in node_by_id}
    for targets in outgoing.values():
        for target_id in targets:
            incoming[target_id] += 1
    ready = deque(node_id for node_id, count in incoming.items() if count == 0)
    visited = 0
    while ready:
        node_id = ready.popleft()
        visited += 1
        for target_id in outgoing[node_id]:
            incoming[target_id] -= 1
            if incoming[target_id] == 0:
                ready.append(target_id)
    if visited != len(node_by_id):
        raise ValueError("画布连线不能形成依赖环")


class VisualMaterialCategory(BaseModel):
    id: str = Field(min_length=1, max_length=64)
    name: str = Field(min_length=1, max_length=120)
    groups: list[str] = Field(default_factory=list, max_length=100)

    @field_validator("groups")
    @classmethod
    def valid_groups(cls, groups: list[str]) -> list[str]:
        if any(not group.strip() or len(group) > 120 for group in groups) or len(groups) != len(
            set(groups)
        ):
            raise ValueError("分组名称必须为 1–120 个字符且不能重复")
        return groups


def default_material_categories() -> list[VisualMaterialCategory]:
    return [
        VisualMaterialCategory(id=key, name=name)
        for key, name in (("character", "人设"), ("scene", "场景"), ("storyboard", "分镜"))
    ]


def design_category_kind(category_id: str | None, name: str = "") -> str | None:
    if category_id == "character" or name.strip() in {"角色", "人设", "角色卡"}:
        return "character"
    if category_id == "scene" or name.strip() in {"场景", "场景卡"}:
        return "scene"
    if category_id in {"prop", "props"} or name.strip() in {"道具", "道具卡"}:
        return "prop"
    return None


def is_design_category(category_id: str | None, name: str = "") -> bool:
    return design_category_kind(category_id, name) is not None


class VisualCanvasGroup(BaseModel):
    id: str = Field(min_length=1, max_length=64)
    title: str = Field(min_length=1, max_length=120)
    node_ids: list[str] = Field(min_length=2, max_length=1000)

    @field_validator("title")
    @classmethod
    def nonblank_title(cls, value: str) -> str:
        if not value.strip():
            raise ValueError("请填写编组名称")
        return value.strip()


class VisualCanvasDocumentPutIn(BaseModel):
    expected_revision: int = Field(ge=0)
    nodes: list[VisualCanvasNode] = Field(max_length=1000)
    edges: list[VisualCanvasEdge] = Field(default_factory=list, max_length=2000)
    categories: list[VisualMaterialCategory] | None = Field(default=None, max_length=100)
    groups: list[VisualCanvasGroup] | None = Field(default=None, max_length=500)
    project_card_ids: list[str] | None = Field(default=None, max_length=1000)

    @field_validator("nodes")
    @classmethod
    def node_ids_are_unique(cls, nodes: list[VisualCanvasNode]) -> list[VisualCanvasNode]:
        ids = [node.id for node in nodes]
        if len(ids) != len(set(ids)):
            raise ValueError("画布节点 ID 不能重复")
        return nodes

    @model_validator(mode="after")
    def graph_is_valid(self) -> VisualCanvasDocumentPutIn:
        _validate_canvas_edges(self.nodes, self.edges)
        if self.groups is not None:
            ids = {group.id for group in self.groups}
            members = [node for group in self.groups for node in group.node_ids]
            nodes = {node.id for node in self.nodes}
            if len(ids) != len(self.groups) or ids & nodes:
                raise ValueError("画布编组 ID 必须唯一")
            if len(members) != len(set(members)) or not nodes.issuperset(members):
                raise ValueError("编组成员必须是画布中的节点，且只能属于一个组")
        if self.project_card_ids is not None and len(self.project_card_ids) != len(
            set(self.project_card_ids)
        ):
            raise ValueError("项目设定卡不能重复")
        if self.categories is not None:
            ids = [category.id for category in self.categories]
            if len(ids) != len(set(ids)):
                raise ValueError("分类 ID 不能重复")
            if any(node.category_id and node.category_id not in ids for node in self.nodes):
                raise ValueError("节点分类不存在")
        return self


class VisualCanvasDocumentOut(BaseModel):
    project_id: str
    nodes: list[VisualCanvasNode]
    edges: list[VisualCanvasEdge]
    revision: int
    updated_at: str
    categories: list[VisualMaterialCategory] = Field(default_factory=default_material_categories)
    groups: list[VisualCanvasGroup] = Field(default_factory=list)
    project_card_ids: list[str] = Field(default_factory=list)


class GenerationTaskOut(BaseModel):
    id: str
    project_id: str
    provider_id: str | None
    model_id: str | None
    provider_kind: Literal[
        "volcengine_image",
        "volcengine_video",
        "zealman_video",
        "autodl_video",
    ]
    kind: Literal["image", "video", "audio"]
    provider_name: str
    model_slug: str
    request_payload: dict
    canvas_node_id: str | None
    provider_task_id: str | None
    status: GenerationTaskStatus
    progress: int
    execution_info: TaskExecutionInfo | None = None
    error_message: str | None
    result_asset_id: str | None
    can_cancel: bool = False
    queue_message: str | None = None
    can_retry_materialization: bool
    revision: int
    created_at: str
    updated_at: str
    completed_at: str | None


class GenerationTaskListOut(BaseModel):
    items: list[GenerationTaskOut]
    total: int
