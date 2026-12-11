"""Project story definitions and explicit, versioned card association commands."""
from typing import Literal
from pydantic import Field
from .creative_workflow import WorkflowModel, Identifier, Title, LongText, CardOut

SettingKind = Literal['character', 'scene', 'prop']

class ProjectSettingCreate(WorkflowModel):
    kind: SettingKind
    title: Title
    design: LongText = ''

class ProjectSettingOut(ProjectSettingCreate):
    id: Identifier
    project_id: Identifier
    card_id: Identifier | None = None
    revision: int

class ProjectSettingUpdate(WorkflowModel):
    title: Title
    design: LongText = ''
    expected_revision: int = Field(ge=0)
    confirmation: str | None = None

class SettingAssociation(WorkflowModel):
    expected_revision: int = Field(ge=0)
    action: Literal['link', 'create', 'unlink']
    direction: Literal['card_to_setting', 'setting_to_card'] = 'card_to_setting'
    card_id: Identifier | None = None
    confirmation: str | None = None

class SettingImpactItem(WorkflowModel):
    id: Identifier
    project_id: Identifier
    project_title: str
    title: str
    revision: int

class SettingImpact(WorkflowModel):
    confirmation: str
    setting: ProjectSettingOut | None = None
    card: CardOut | None = None
    affected: list[SettingImpactItem] = Field(default_factory=list)

class SettingAssociationResult(WorkflowModel):
    setting: ProjectSettingOut
    card: CardOut | None = None
