"""Explicit Visual database migrations."""

from fpl_visual.workshop.storage.migrations.versions.v0001 import SQL
from fpl_visual.workshop.storage.migrations.versions.v0002 import SQL as CANVAS_RETENTION
from fpl_visual.workshop.storage.migrations.versions.v0003 import SQL as CANVAS_OPERATIONS
from fpl_visual.workshop.storage.migrations.versions.v0004 import SQL as SEGMENT_HANDOFFS
from fpl_visual.workshop.storage.migrations.versions.v0005 import SQL as MIGRATION_RECEIPTS
from fpl_visual.workshop.storage.migrations.versions.v0006 import SQL as SNAPSHOT_IMPORTS
from fpl_visual.workshop.storage.migrations.versions.v0007 import (
    SQL as COMPOSITION_DISPATCH,
)
from fpl_visual.workshop.storage.migrations.versions.v0008 import SQL as GENERATION_DISPATCH
from fpl_visual.workshop.storage.migrations.versions.v0009 import SQL as REVIEW_DISPATCH
from fpl_visual.workshop.storage.migrations.versions.v0010 import SQL as ASSISTANT_DISPATCH
from fpl_visual.workshop.storage.migrations.versions.v0011 import (
    SQL as RETIRE_VISUAL_DIALOGUE,
)
from fpl_visual.workshop.storage.migrations.versions.v0012 import SQL as PREVIS_SCENES
from fpl_visual.workshop.storage.migrations.versions.v0013 import SQL as CREATIVE_WORKFLOW
from fpl_visual.workshop.storage.migrations.versions.v0014 import SQL as ACCOUNT_ASSET_CARDS
from fpl_visual.workshop.storage.migrations.versions.v0015 import (
    SQL as CANVAS_GROUPS_AND_CARDS,
)
from fpl_visual.workshop.storage.migrations.versions.v0016 import SQL as STORYBOARDS
from fpl_visual.workshop.storage.migrations.versions.v0017 import SQL as CREATION_LINKS
from fpl_visual.workshop.storage.migrations.versions.v0018 import SQL as CARD_VOICE
from fpl_visual.workshop.storage.migrations.versions.v0019 import SQL as SCRIPT_SCENES
from fpl_visual.workshop.storage.migrations.versions.v0020 import SQL as PROJECT_SETTINGS
from fpl_visual.workshop.storage.migrations.versions.v0021 import SQL as PROJECT_COPIES
from fpl_visual.workshop.storage.migrations.versions.v0022 import SQL as DESIGN_COPIES
from fpl_visual.workshop.storage.migrations.versions.v0023 import SQL as OUTPUT_INPUTS
from fpl_visual.workshop.storage.migrations.versions.v0024 import SQL as CARD_CLEANUP
from fpl_visual.workshop.storage.migrations.versions.v0025 import SQL as CARD_FORCE_UNLINK
from fpl_visual.runtime.database.migrations import Migration

MIGRATIONS = (
    Migration("0001_visual_owned_projects", SQL),
    Migration("0002_canvas_reference_mutations", CANVAS_RETENTION),
    Migration("0003_canvas_operation_receipts", CANVAS_OPERATIONS),
    Migration("0004_visual_segment_handoffs", SEGMENT_HANDOFFS),
    Migration("0005_visual_migration_receipts", MIGRATION_RECEIPTS),
    Migration("0006_visual_snapshot_imports", SNAPSHOT_IMPORTS),
    Migration("0007_visual_composition_dispatches", COMPOSITION_DISPATCH),
    Migration("0008_visual_generation_dispatches", GENERATION_DISPATCH),
    Migration("0009_visual_review_dispatches", REVIEW_DISPATCH),
    Migration("0010_visual_assistant_dispatches", ASSISTANT_DISPATCH),
    Migration("0011_retire_visual_conversations", RETIRE_VISUAL_DIALOGUE),
    Migration("0012_visual_previs_scenes", PREVIS_SCENES),
    Migration("0013_visual_creative_workflow", CREATIVE_WORKFLOW),
    Migration("0014_visual_account_asset_cards", ACCOUNT_ASSET_CARDS),
    Migration("0015_visual_canvas_groups_and_cards", CANVAS_GROUPS_AND_CARDS),
    Migration("0016_visual_storyboards", STORYBOARDS),
    Migration("0017_visual_creation_links", CREATION_LINKS),
    Migration("0018_visual_card_voice", CARD_VOICE),
    Migration("0019_visual_script_scenes", SCRIPT_SCENES),
    Migration("0020_visual_project_settings", PROJECT_SETTINGS),
    Migration("0021_visual_project_copies", PROJECT_COPIES),
    Migration("0022_visual_design_copies", DESIGN_COPIES),
    Migration("0023_visual_output_inputs", OUTPUT_INPUTS),
    Migration("0024_visual_card_cleanup", CARD_CLEANUP),
    Migration("0025_visual_card_force_unlink", CARD_FORCE_UNLINK),
)
