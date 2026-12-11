"""Script and account-card values, independent of persistence and transport."""

from typing import Annotated, Literal

from pydantic import BaseModel, ConfigDict, Field, StringConstraints, model_validator, computed_field

Identifier = Annotated[
    str, StringConstraints(pattern=r"^[0-9a-f]{8}(-[0-9a-f]{4}){3}-[0-9a-f]{12}$")
]
Title = Annotated[str, StringConstraints(strip_whitespace=True, min_length=1, max_length=120)]
LongText = Annotated[str, StringConstraints(max_length=12_000)]


class WorkflowModel(BaseModel):
    model_config = ConfigDict(extra="forbid")


class ScriptMention(WorkflowModel):
    setting_id: Identifier
    start: int = Field(ge=0)
    end: int = Field(gt=0)


class ScriptBlock(WorkflowModel):
    id: Identifier
    kind: Literal['narrative', 'dialogue', 'monologue', 'sound', 'music'] = 'narrative'
    text: LongText = ''
    separator: Annotated[str, StringConstraints(pattern=r'^[\t \r\n]*$', max_length=12000)] = '\n\n'
    speaker_name: Annotated[str, StringConstraints(max_length=120)] = ''
    speaker_card_id: Identifier | None = None
    speaker_setting_id: Identifier | None = None
    mentions: list[ScriptMention] = Field(default_factory=list, max_length=200)


class ScriptShot(WorkflowModel):
    id: Identifier
    title: Title
    heading: Annotated[str, StringConstraints(max_length=240)] = ""
    setting_ids: list[Identifier] = Field(default_factory=list, max_length=500,
                                          description='手动补充的本项目设定；正文和角色引用另行汇总')
    blocks: list[ScriptBlock] = Field(default_factory=list, max_length=200)

    @model_validator(mode='before')
    @classmethod
    def import_text(cls, value):
        if isinstance(value, dict):
            value = dict(value)
            legacy = value.pop('text', '')
            if 'blocks' not in value and legacy and 'id' in value:
                if not isinstance(legacy, str) or not isinstance(value['id'], str):
                    raise ValueError('镜头标识与正文必须是字符串')
                from fpl_visual.workshop.script_blocks import split_script_text
                value['blocks'] = split_script_text(legacy, value['id'])
        return value

    @computed_field
    @property
    def text(self) -> str:
        return ''.join(block.text + block.separator for block in self.blocks)

    @model_validator(mode='after')
    def block_text_limit(self):
        self.setting_ids = list(dict.fromkeys(self.setting_ids))
        if len(self.text) > 12000:
            raise ValueError('镜头正文不能超过 12000 字')
        return self


class ScriptScene(WorkflowModel):
    id: Identifier
    title: Title
    interior: Literal["", "内景", "外景", "内外景"] = ""
    location: Annotated[str, StringConstraints(max_length=240)] = ""
    time: Annotated[str, StringConstraints(max_length=240)] = ""
    characters: Annotated[str, StringConstraints(max_length=1200)] = ""
    props: Annotated[str, StringConstraints(max_length=1200)] = ""
    synopsis: LongText = ""
    atmosphere: Annotated[str, StringConstraints(max_length=1200)] = ""
    cinematography: Annotated[str, StringConstraints(max_length=1200)] = ""
    scene_card_id: Identifier | None = None
    character_card_ids: list[Identifier] = Field(default_factory=list, max_length=80)
    prop_card_ids: list[Identifier] = Field(default_factory=list, max_length=80)
    character_bindings: dict[Title, Identifier] = Field(default_factory=dict, max_length=80)
    prop_bindings: dict[Title, Identifier] = Field(default_factory=dict, max_length=80)
    shots: list[ScriptShot] = Field(default_factory=list, max_length=200)

    @model_validator(mode="after")
    def include_named_cards(self):
        for kind in ('character', 'prop'):
            field = f'{kind}_card_ids'
            ids = list(dict.fromkeys([*getattr(self, field), *getattr(self, f'{kind}_bindings').values()]))
            if len(ids) > 80:
                raise ValueError('每个场景的同类素材关联最多 80 项')
            setattr(self, field, ids)
        return self


class ScriptEpisode(WorkflowModel):
    id: Identifier
    title: Title
    scenes: list[ScriptScene] = Field(default_factory=list, max_length=200)


class ScriptDocument(WorkflowModel):
    episodes: list[ScriptEpisode] = Field(default_factory=list, max_length=100)

    @model_validator(mode="after")
    def validate_document(self):
        ids = [episode.id for episode in self.episodes]
        scenes = [scene for episode in self.episodes for scene in episode.scenes]
        ids.extend(scene.id for scene in scenes)
        ids.extend(shot.id for scene in scenes for shot in scene.shots)
        ids.extend(block.id for scene in scenes for shot in scene.shots for block in shot.blocks)
        if len(ids) != len(set(ids)):
            raise ValueError("集、场景、镜头与 Block 的标识不能重复")
        if any(sum(len(scene.shots) for scene in episode.scenes) > 200 for episode in self.episodes):
            raise ValueError("每集最多包含 200 个镜头")
        if len(self.model_dump_json().encode()) > 2 * 1024 * 1024:
            raise ValueError("剧本文档不能超过 2 MiB")
        return self


class ScriptUpdate(ScriptDocument):
    expected_revision: int = Field(ge=0)


class ScriptOut(ScriptDocument):
    revision: int = Field(ge=0)


class ScriptSource(WorkflowModel):
    scene_id: Identifier
    revision: int = Field(ge=0)


class CardData(WorkflowModel):
    kind: Literal["character", "scene", "prop", "storyboard"]
    title: Title
    design: LongText = ""
    voice_asset_id: Identifier | None = None
    source: ScriptSource | None = None
    parent_id: Identifier | None = None
    parent_asset_id: Identifier | None = None
    candidate_task_ids: list[Identifier] = Field(default_factory=list, max_length=80)
    candidate_asset_ids: list[Identifier] = Field(default_factory=list, max_length=80)
    adopted_asset_id: Identifier | None = None
    model_asset_key: Annotated[str, StringConstraints(max_length=180)] | None = None
    archived: bool = False

    @model_validator(mode="after")
    def validate_voice(self):
        if self.voice_asset_id is not None and self.kind != "character":
            raise ValueError("只有角色卡可以绑定角色语音")
        return self


def current_card_data(value: dict) -> dict:
    """Read legacy records/archives without reviving retired design fields."""
    if not isinstance(value, dict):
        raise ValueError("设定卡结构无效")
    return {key: item for key, item in value.items() if key not in {"facts", "proposed_design"}}


class CardUpdate(CardData):
    expected_revision: int = Field(ge=0)
    sync_confirmation: str | None = None


class CardOut(CardData):
    id: Identifier
    revision: int = Field(ge=0)
    source_project_id: str | None = None
    media_projects: dict[str, str | None] = Field(default_factory=dict)


class ReferenceImageRegistration(WorkflowModel):
    request_id: Annotated[str, StringConstraints(min_length=1, max_length=64)]
    expected_revision: int = Field(ge=0)
    asset_id: Identifier
    kind: Literal["character", "scene", "prop"]
    title: Title
    reuse_card_id: Identifier | None = None


class ReferenceImageRegistered(WorkflowModel):
    card: CardOut
    project_card_ids: list[Identifier]
    revision: int = Field(ge=0)
    reused: bool
