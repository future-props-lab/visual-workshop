from typing import Literal

from pydantic import BaseModel, Field, model_validator
from .input_revision import VisualOutputInputRevision


class VisualNodeOutputOut(BaseModel):
    id: str
    node_id: str
    version: int
    kind: Literal["text", "image", "video", "audio"]
    asset_id: str | None
    inspection_asset_id: str | None = None
    text: str | None
    source: Literal["generated", "uploaded", "text", "legacy"]
    generation_task_id: str | None
    input_snapshot: list[dict]
    input_revision: VisualOutputInputRevision | None = None
    is_final: bool
    created_at: str

    @model_validator(mode="after")
    def input_kind_matches_output(self):
        if self.input_revision and self.input_revision.kind != self.kind:
            raise ValueError("输出与输入版本类型不一致")
        return self


class VisualNodeOutputListOut(BaseModel):
    items: list[VisualNodeOutputOut]
    total: int


class VisualNodeOutputCreateIn(BaseModel):
    expected_revision: int = Field(ge=0)
    asset_id: str | None = None
    text: str | None = Field(default=None, max_length=20_000)


class VisualNodeFinalOutputIn(BaseModel):
    expected_revision: int = Field(ge=0)
    output_id: str


class VisualOutputInputBindingIn(BaseModel):
    expected_revision: int = Field(ge=0)
    generation_task_id: str = Field(min_length=1, max_length=64)


class VisualOutputInputCandidate(BaseModel):
    generation_task_id: str
    created_at: str
    input_revision: VisualOutputInputRevision


class VisualOutputInputCandidatesOut(BaseModel):
    items: list[VisualOutputInputCandidate]
