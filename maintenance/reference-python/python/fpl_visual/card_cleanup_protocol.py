"""Owned, body-bound Visual → Assets cleanup interface."""

import hashlib
import json
import re
from typing import Literal

from pydantic import BaseModel, ConfigDict, Field, model_validator

PREFIX = "/_internal/v1/visual-card-cleanup"
PUBLIC = "/v1/visual-workshop/asset-cards"


class CleanupAssetQuery(BaseModel):
    model_config = ConfigDict(extra="forbid")
    action: Literal["inspect", "delete"]
    files: dict[str, int] = Field(max_length=500)

    @model_validator(mode="after")
    def require_delete_versions(self):
        if self.action == "delete" and any(revision < 0 for revision in self.files.values()):
            raise ValueError("删除文件必须提供非负版本号")
        return self

    @property
    def digest(self):
        return hashlib.sha256(
            json.dumps(self.model_dump(), sort_keys=True, separators=(",", ":")).encode()
        ).hexdigest()


class CleanupAsset(BaseModel):
    id: str
    title: str = ""
    revision: int = 0
    byte_size: int = 0
    media_kind: str = "unknown"
    status: Literal["ready", "deleted", "skipped"]
    reason: str = ""


class CleanupAssets(BaseModel):
    items: list[CleanupAsset]


def cleanup_grant(grant):
    return (
        grant.caller == "visual"
        and grant.target_service == "assets"
        and grant.purpose == "visual.card-cleanup"
        and grant.target_method == "POST"
        and grant.target_sha256 is None
        and bool(re.fullmatch(PREFIX + r"/[a-f0-9]{64}", grant.target_path))
        and grant.source_method == "POST"
        and bool(
            re.fullmatch(
                PUBLIC + r"/(?:deletion-impact|deletions|cleanups/[0-9a-f-]{36}/retry)",
                grant.source_path,
            )
        )
    )
