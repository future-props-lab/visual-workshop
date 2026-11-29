"""Narrow component delegation for an authenticated same-owner project copy."""

import re

from fpl_visual.contracts.asset_library.descriptions import ID
from fpl_visual.contracts.visual_workshop.visual_paths import SOURCE
from fpl_visual.contracts.visual_workshop.visual_snapshot import (
    ARCHIVE_PURPOSE,
    ASSET_PURPOSE,
    MODEL_PURPOSE,
    archive_target,
    asset_target,
    model_target,
)


def copy_grant(grant):
    source = re.fullmatch(rf"{SOURCE}/({ID})/copies", grant.source_path)
    if (
        grant.caller != "visual"
        or grant.source_method != "POST"
        or source is None
        or grant.target_sha256 is not None
    ):
        return False
    if (grant.purpose, grant.target_service) == (ASSET_PURPOSE, "assets"):
        target = asset_target(grant.target_method, grant.target_path) or design_asset_target(
            grant.target_method, grant.target_path
        )
        return bool(
            target
            and target[1] == source[1]
            and target[2] in {"metadata", "design-metadata", "originals"}
        )
    if (grant.purpose, grant.target_service) == (MODEL_PURPOSE, "models"):
        return bool(model_target(grant.target_method, grant.target_path))
    return (grant.purpose, grant.target_service) == (ARCHIVE_PURPOSE, "assets") and bool(
        archive_target(grant.target_method, grant.target_path)
    )


def copy_source(method, path):
    return method == "POST" and bool(re.fullmatch(rf"{SOURCE}/({ID})/copies", path))


def design_asset_target(method, path):
    from fpl_visual.contracts.visual_workshop.visual_snapshot import ASSETS

    return method == "POST" and re.fullmatch(
        rf"{ASSETS}/({ID})/(design-metadata)/([a-f0-9]{{64}})", path
    )
