"""Versioned input configuration, separate from resolved generation inputs."""

from typing import Literal

from pydantic import BaseModel, Field, model_validator


class VisualInputEdge(BaseModel):
    id: str = Field(min_length=1, max_length=64)
    source_node_id: str = Field(min_length=1, max_length=64)
    target_node_id: str = Field(min_length=1, max_length=64)
    binding: Literal["final", "fixed"] = "final"
    output_id: str | None = None
    purpose: Literal["reference", "context", "first_frame", "last_frame"] = "reference"

    @model_validator(mode="after")
    def valid_binding(self):
        if (self.binding == "fixed") != (self.output_id is not None):
            raise ValueError("固定引用必须指定输出版本")
        return self


class VisualInputDesignReference(BaseModel):
    card_id: str = Field(min_length=1, max_length=64)
    card_revision: int = Field(ge=0)
    asset_id: str = Field(min_length=1, max_length=64)
    title: str = Field(min_length=1, max_length=120)


class VisualInputReferenceSnapshot(BaseModel):
    # These are binding rules. A `final` edge deliberately continues following upstream.
    mode: Literal["text", "image", "frames", "reference", "music", "sfx"] | None = None
    reference_asset_id: str | None = None
    reference_asset_ids: list[str] = Field(default_factory=list, max_length=30)
    first_frame_asset_id: str | None = None
    last_frame_asset_id: str | None = None
    audio_asset_ids: list[str] = Field(default_factory=list, max_length=10)
    video_asset_ids: list[str] = Field(default_factory=list, max_length=10)
    design_references: list[VisualInputDesignReference] = Field(default_factory=list, max_length=30)
    reference_subjects: dict[str, str] | None = Field(default=None, max_length=60)
    reference_order: list[str] | None = Field(default=None, max_length=60)
    prompt_reference_names: dict[str, str] = Field(default_factory=dict, max_length=50)
    legacy_subject: str = Field(default="", max_length=6000)
    incoming_edges: list[VisualInputEdge] = Field(default_factory=list, max_length=2000)

    @model_validator(mode="after")
    def unique_inputs(self):
        for values in (self.reference_asset_ids, self.audio_asset_ids, self.video_asset_ids):
            if len(values) != len(set(values)):
                raise ValueError("同类引用素材不能重复")
        if self.reference_order is not None and len(self.reference_order) != len(set(self.reference_order)):
            raise ValueError("参考顺序不能重复")
        if len({edge.id for edge in self.incoming_edges}) != len(self.incoming_edges):
            raise ValueError("输入引用不能重复")
        return self
