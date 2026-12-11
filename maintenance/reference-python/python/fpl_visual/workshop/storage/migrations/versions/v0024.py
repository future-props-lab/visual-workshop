"""Reserve cleanup media at every persisted Visual write, including legacy paths.

Reservations survive lost remote acknowledgements. Deleted IDs stay fenced; IDs
are never recycled. Skipped files are released. Existing references are audited
under the same SQLite write lock before creating a reservation.
"""
SQL = '''
CREATE TABLE visual_card_cleanups (
 owner_user_id VARCHAR(36) NOT NULL, request_id VARCHAR(36) NOT NULL,
 fingerprint VARCHAR(64) NOT NULL, deleted_card_ids JSON NOT NULL, changed_cards JSON NOT NULL,
 PRIMARY KEY(owner_user_id, request_id)
);
CREATE TABLE visual_card_cleanup_files (
 owner_user_id VARCHAR(36) NOT NULL, request_id VARCHAR(36) NOT NULL,
 asset_id VARCHAR(36) NOT NULL, revision INTEGER NOT NULL, status VARCHAR(16) NOT NULL, data JSON NOT NULL,
 PRIMARY KEY(owner_user_id, request_id, asset_id)
);
CREATE INDEX ix_card_cleanup_reserved ON visual_card_cleanup_files(asset_id, status);
'''
# Protect the complete stored input, not just current covers. Text matching is
# deliberately conservative: never let a legacy writer bypass an active fence.
FIELDS = {
 'visual_asset_cards': ('data', 'media_projects'),
 'visual_canvas_documents': ('nodes',),
 'visual_previs_scenes': ('document',),
 'visual_scripts': ('episodes',),
 'visual_storyboards': ('shots',),
 'visual_creation_links': ('scenes', 'objects'),
 'visual_generation_tasks': ('request_payload', 'input_revision', 'result_asset_id'),
 'visual_generation_batches': ('source_items', 'result_asset_id'),
 'visual_node_outputs': ('asset_id', 'inspection_asset_id', 'input_snapshot', 'input_revision'),
}
for table, fields in FIELDS.items():
    match = ' OR '.join(f"instr(COALESCE(NEW.{field}, ''), asset_id) > 0" for field in fields)
    for event in ('INSERT', 'UPDATE'):
        SQL += f'''
CREATE TRIGGER {table}_cleanup_{event.lower()} BEFORE {event} ON {table}
WHEN EXISTS (SELECT 1 FROM visual_card_cleanup_files WHERE status IN ('pending', 'deleted') AND ({match}))
BEGIN SELECT RAISE(ABORT, 'visual_card_media_cleanup'); END;
'''
