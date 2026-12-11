"""Keep force-unlink summaries and recoverable canvas reference decisions."""
SQL = '''
ALTER TABLE visual_card_cleanups ADD COLUMN detached_documents JSON NOT NULL DEFAULT '[]';
ALTER TABLE visual_card_cleanups ADD COLUMN reference_request_ids JSON NOT NULL DEFAULT '[]';
'''
