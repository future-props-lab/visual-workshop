"""Archive staging in the Motion-only Assets trust domain."""

from fpl_visual.media.motion.motion_archives import MotionArchives
from fpl_visual.media.transport.service.archive_http import archive_router
from fpl_visual.contracts.motion_compositor.motion_snapshot import (
    ARCHIVE_PREFIX,
    MotionArchiveManifest,
    motion_archive_target,
)
from fpl_visual.runtime.files.signed_payloads import ModelOutputDescription

router = archive_router(
    prefix=ARCHIVE_PREFIX,
    archive_target=motion_archive_target,
    auth_field="motion_archive_auth",
    archive_factory=MotionArchives,
    descriptor_type=ModelOutputDescription,
    manifest_type=MotionArchiveManifest,
    max_manifest_bytes=128 * 1024,
)
