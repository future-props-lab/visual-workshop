"""Scene hierarchy migration, stable production sources and revision protection."""
import json
import sqlite3
from io import BytesIO
from uuid import uuid4

from fpl_visual.runtime.database.migrations import apply
from fpl_visual.workshop.storage.migrations.registry import MIGRATIONS


def test_one_time_script_migration_retains_all_shots_and_revision(tmp_path):
    path = tmp_path / "service.db"
    apply(path, "visual", MIGRATIONS[:-1])
    shots = [{"id": str(uuid4()), "title": f"镜头{i}", "heading": "外景", "text": f"正文{i}"} for i in range(8)]
    episode = {"id": str(uuid4()), "title": "第1集", "scenes": shots}
    with sqlite3.connect(path) as db:
        # Foreign keys are deliberately disabled only for this migration-unit fixture.
        db.execute("INSERT INTO visual_scripts (project_id, episodes, revision) VALUES (?, ?, ?)",
                   (str(uuid4()), json.dumps([episode]), 7))
    apply(path, "visual", MIGRATIONS)
    with sqlite3.connect(path) as db:
        raw, revision = db.execute("SELECT episodes, revision FROM visual_scripts").fetchone()
    value = json.loads(raw)
    assert value[0]["scenes"][0]["title"] == "待整理场景"
    assert value[0]["scenes"][0]["shots"] == shots
    assert revision == 7
    apply(path, "visual", MIGRATIONS)
    with sqlite3.connect(path) as db:
        assert db.execute("SELECT episodes FROM visual_scripts").fetchone()[0] == raw


async def test_hierarchy_roundtrip_move_and_production_source(application):
    _, client, _ = application
    project = (await client.post('/v1/visual-workshop/projects', json={'title': '三级剧本', 'kind': 'canvas'})).json()
    root = '/v1/visual-workshop/projects/' + project['id']
    shot = {'id': str(uuid4()), 'title': '举杯', 'heading': '近景', 'text': '举起蓝杯'}
    scenes = [{'id': str(uuid4()), 'title': '屋顶', 'location': '屋顶', 'shots': [shot]},
              {'id': str(uuid4()), 'title': '室内', 'shots': []}]
    episodes = [{'id': str(uuid4()), 'title': '第1集', 'scenes': scenes}]
    saved = await client.put(root + '/script', json={'expected_revision': 0, 'episodes': episodes})
    assert saved.is_success, saved.text
    production = {'id': str(uuid4()), 'title': '制作举杯', 'source': {'scene_id': shot['id'], 'revision': 1}}
    linked = await client.put(root + '/storyboard', json={'expected_revision': 0, 'shots': [production]})
    assert linked.is_success, linked.text
    scenes[0]['shots'] = []
    scenes[1]['shots'] = [shot]
    moved = await client.put(root + '/script', json={'expected_revision': 1, 'episodes': episodes})
    assert moved.is_success, moved.text
    assert (await client.get(root + '/script')).json() == moved.json()
    assert (await client.get(root + '/storyboard')).json() == linked.json()
    snapshot = await client.get(root + '/snapshot')
    assert snapshot.is_success, snapshot.text
    copied = await client.post('/v1/visual-workshop/projects/snapshot-imports',
                               files={'file': ('scenes.zip', BytesIO(snapshot.content), 'application/zip')})
    assert copied.is_success, copied.text
    copy_root = '/v1/visual-workshop/projects/' + copied.json()['project']['id']
    assert (await client.get(copy_root + '/script')).json() == moved.json()
    assert (await client.get(copy_root + '/storyboard')).json()['shots'][0]['source'] == linked.json()['shots'][0]['source']
    assert (await client.put(root + '/script', json={'expected_revision': 1, 'episodes': []})).status_code == 409
    # Fixed three-level writes; the retired two-level payload cannot erase grouping.
    assert (await client.put(root + '/script', json={'expected_revision': 2, 'episodes': [
        {'id': episodes[0]['id'], 'title': '第1集', 'scenes': [shot]}
    ]})).status_code == 422
    duplicate = json.loads(json.dumps(episodes))
    duplicate[0]['scenes'][0]['shots'] = [shot]
    assert (await client.put(root + '/script', json={'expected_revision': 2, 'episodes': duplicate})).status_code == 422
