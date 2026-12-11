"""Shot-level definitions are portable project references, independent of media cards."""
from io import BytesIO
from uuid import uuid4

import pytest

from test_project_settings import PREFIX, project, setting


def document(setting_ids=None):
    shot = {'id': str(uuid4()), 'title': '递杯对话', 'blocks': [
        {'id': str(uuid4()), 'kind': 'narrative', 'text': '他递出杯子。', 'separator': ''}]}
    if setting_ids is not None:
        shot['setting_ids'] = setting_ids
    return {'expected_revision': 0, 'episodes': [{'id': str(uuid4()), 'title': '第一集', 'scenes': [
        {'id': str(uuid4()), 'title': '窗边', 'shots': [shot]}]}]}


def first_shot(value):
    return value['episodes'][0]['scenes'][0]['shots'][0]


async def test_manual_links_save_deduplicate_rename_and_roundtrip_snapshot(application):
    _, client, _ = application
    root = await project(client)
    definitions = [await setting(client, root, kind, title) for kind, title in [
        ('character', '林舟'), ('scene', '咖啡馆'), ('scene', '窗外'), ('prop', '蓝杯')]]
    ids = [item['id'] for item in definitions]
    payload = document([*ids, ids[0]])
    response = await client.put(root + '/script', json=payload)
    assert response.is_success, response.text
    assert first_shot(response.json())['setting_ids'] == ids
    assert (await client.get(root + '/canvas')).json()['project_card_ids'] == []
    assert (await client.get(root + '/settings')).json()[0]['card_id'] is None
    renamed = await client.put(root + '/settings/' + ids[0], json={
        'title': '小舟', 'design': '新描述', 'expected_revision': definitions[0]['revision']})
    assert renamed.is_success, renamed.text
    saved = (await client.get(root + '/script')).json()
    assert first_shot(saved)['setting_ids'] == ids
    assert first_shot(saved)['blocks'][0]['text'] == '他递出杯子。'
    archive = await client.get(root + '/snapshot')
    assert archive.is_success, archive.text
    imported = await client.post(PREFIX + '/projects/snapshot-imports', files={
        'file': ('shot-settings.zip', BytesIO(archive.content), 'application/zip')})
    assert imported.is_success, imported.text
    copied = PREFIX + '/projects/' + imported.json()['project']['id']
    new_settings = (await client.get(copied + '/settings')).json()
    new_ids = first_shot((await client.get(copied + '/script')).json())['setting_ids']
    assert len(new_ids) == 4 and not set(new_ids) & set(ids)
    by_id = {item['id']: item for item in new_settings}
    assert [by_id[identity]['title'] for identity in new_ids] == ['小舟', '咖啡馆', '窗外', '蓝杯']


async def test_old_document_and_conflict_preserve_stored_links(application):
    _, client, _ = application
    root = await project(client)
    payload = document()
    response = await client.put(root + '/script', json=payload)
    assert response.is_success, response.text
    assert first_shot(response.json())['setting_ids'] == []
    prop = await setting(client, root, 'prop', '蓝杯')
    first_shot(payload)['setting_ids'] = [prop['id']]
    payload['expected_revision'] = 1
    response = await client.put(root + '/script', json=payload)
    assert response.is_success, response.text
    updated = response.json()
    first_shot(payload)['setting_ids'] = []
    assert (await client.put(root + '/script', json=payload)).status_code == 409
    assert (await client.get(root + '/script')).json() == updated
    # A later XML/body edit, represented by a blocks-only change, retains manual links.
    first_shot(updated)['blocks'][0]['text'] = '修改后的正文。'
    response = await client.put(root + '/script', json={'episodes': updated['episodes'], 'expected_revision': updated['revision']})
    assert response.is_success, response.text
    assert first_shot(response.json())['setting_ids'] == [prop['id']]


@pytest.mark.parametrize('invalid', ['missing', 'other_project', 'malformed', 'over_limit'])
async def test_reject_invalid_manual_links_atomically(application, invalid):
    _, client, _ = application
    root = await project(client)
    valid = await setting(client, root, 'prop', '蓝杯')
    original = await client.put(root + '/script', json=document([valid['id']]))
    assert original.is_success, original.text
    payload = {'expected_revision': original.json()['revision'], 'episodes': original.json()['episodes']}
    ids = [str(uuid4())]
    if invalid == 'other_project':
        other = await project(client)
        ids = [(await setting(client, other))['id']]
    elif invalid == 'malformed':
        ids = ['not-an-id']
    elif invalid == 'over_limit':
        ids = [str(uuid4()) for _ in range(501)]
    first_shot(payload)['setting_ids'] = ids
    rejected = await client.put(root + '/script', json=payload)
    assert rejected.status_code == 422, rejected.text
    assert (await client.get(root + '/script')).json() == original.json()
