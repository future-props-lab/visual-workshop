"""Explicit, idempotent local data upgrade run by the provider initializer."""
import json
import sqlite3
from fpl_visual.workshop.schemas.creative_workflow import ScriptOut
from fpl_visual.workshop.script_blocks import stored_episodes


def upgrade_script_blocks(path):
    with sqlite3.connect(path) as db:
        db.execute('BEGIN IMMEDIATE')
        for project, raw, revision in db.execute('SELECT project_id, episodes, revision FROM visual_scripts').fetchall():
            episodes = json.loads(raw)
            if all('blocks' in shot and 'text' not in shot for e in episodes for s in e['scenes'] for shot in s['shots']):
                continue
            document = ScriptOut(episodes=episodes, revision=revision)
            updated = stored_episodes(document.episodes)
            # No content edits or revision bump: existing provenance remains valid.
            db.execute('UPDATE visual_scripts SET episodes=? WHERE project_id=?',
                       (json.dumps(updated, ensure_ascii=False), project))
