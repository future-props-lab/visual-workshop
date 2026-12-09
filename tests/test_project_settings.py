"""Project/card directions, fanout, CAS, ownership and portable atomic references."""
from uuid import uuid4
from io import BytesIO
import pytest

PREFIX = '/v1/visual-workshop'
async def project(client, title='项目'):
    response = await client.post(PREFIX + '/projects', json={'title': title, 'kind': 'canvas'})
    assert response.is_success, response.text
    return PREFIX + '/projects/' + response.json()['id']

async def setting(client, root, kind='character', title='林舟', design='剧本设定'):
    response = await client.post(root + '/settings', json={'kind': kind, 'title': title, 'design': design})
    assert response.is_success, response.text
    return response.json()

async def card(client, kind='character', title='已有卡', design='卡片描述'):
    response = await client.post(PREFIX + '/asset-cards', json={'kind': kind, 'title': title, 'design': design})
    assert response.is_success, response.text
    return response.json()

async def link(client, root, subject, target, direction='card_to_setting', token=None):
    if token is None:
        response = await client.get(root + '/settings/' + subject['id'] + '/impact', params={'card_id': target['id']})
        assert response.is_success, response.text
        token = response.json()['confirmation']
    return await client.post(root + '/settings/' + subject['id'] + '/association', json={
        'action': 'link', 'expected_revision': subject['revision'], 'direction': direction,
        'card_id': target['id'], 'confirmation': token,
    })

@pytest.mark.parametrize('kind', ['character', 'scene', 'prop'])
async def test_both_directions_and_bidirectional_fanout(application, kind):
    _, client, _ = application
    first, second = await project(client, '项目一'), await project(client, '项目二')
    a = await setting(client, first, kind)
    b = await setting(client, second, kind, '其他名称')
    c = await card(client, kind)
    response = await link(client, first, a, c)
    assert response.is_success, response.text
    a = response.json()['setting']
    assert (a['title'], a['design']) == (c['title'], c['design'])
    response = await link(client, second, b, c, 'setting_to_card')
    assert response.is_success, response.text
    b, c = response.json()['setting'], response.json()['card']
    assert c['title'] == '其他名称'
    a = (await client.get(first + '/settings')).json()[0]
    assert a['title'] == b['title']
    impact = (await client.get(first + '/settings/' + a['id'] + '/impact')).json()
    assert len(impact['affected']) == 2
    body = {'title': '统一新名', 'design': '统一描述', 'expected_revision': a['revision']}
    response = await client.put(first + '/settings/' + a['id'], json=body)
    assert response.status_code == 409  # Cannot silently fan out without confirmation.
    response = await client.put(first + '/settings/' + a['id'], json={**body, 'confirmation': impact['confirmation']})
    assert response.is_success, response.text
    a = response.json()
    assert (await client.get(second + '/settings')).json()[0]['title'] == '统一新名'
    c = (await client.get(PREFIX + '/asset-cards/' + c['id'])).json()
    assert c['design'] == '统一描述'
    impact = (await client.get(PREFIX + '/asset-cards/' + c['id'] + '/settings/impact')).json()
    body = {key: value for key, value in c.items() if key not in {'id', 'revision', 'source_project_id', 'media_projects'}}
    response = await client.put(PREFIX + '/asset-cards/' + c['id'], json={**body, 'title': '卡侧修改',
        'expected_revision': c['revision'], 'sync_confirmation': impact['confirmation']})
    assert response.is_success, response.text
    for root in (first, second):
        assert (await client.get(root + '/settings')).json()[0]['title'] == '卡侧修改'
    a = (await client.get(first + '/settings')).json()[0]
    response = await client.post(first + '/settings/' + a['id'] + '/association', json={'action': 'unlink', 'expected_revision': a['revision']})
    assert response.is_success, response.text
    detached = response.json()['setting']
    assert detached['card_id'] is None and detached['title'] == '卡侧修改'
    assert (await client.put(first + '/settings/' + detached['id'], json={'title': '独立名字', 'design': '', 'expected_revision': detached['revision']})).is_success
    assert (await client.get(PREFIX + '/asset-cards/' + c['id'])).json()['title'] == '卡侧修改'

async def test_create_reference_rename_snapshot_and_conflict(application):
    _, client, _ = application
    root = await project(client)
    a = await setting(client, root)
    create = await client.post(root + '/settings/' + a['id'] + '/association', json={'action': 'create', 'expected_revision': a['revision']})
    assert create.is_success, create.text
    a, c = create.json()['setting'], create.json()['card']
    assert c['title'] == a['title'] and c['design'] == a['design']
    assert c['id'] in (await client.get(root + '/canvas')).json()['project_card_ids']
    ids = [str(uuid4()) for _ in range(4)]
    narrative = '😀林舟看向林舟。'
    payload = {'expected_revision': 0, 'episodes': [{'id': ids[0], 'title': '第一集', 'scenes': [
        {'id': ids[1], 'title': '咖啡馆', 'shots': [{'id': ids[2], 'title': '全景', 'blocks': [
            {'id': ids[3], 'text': narrative, 'mentions': [{'setting_id': a['id'], 'start': 2, 'end': 4}]}]}]}]}]}
    response = await client.put(root + '/script', json=payload)
    assert response.is_success, response.text
    impact = (await client.get(root + '/settings/' + a['id'] + '/impact')).json()
    response = await client.put(root + '/settings/' + a['id'], json={'title': '小舟', 'design': a['design'],
        'expected_revision': a['revision'], 'confirmation': impact['confirmation']})
    assert response.is_success, response.text
    document = (await client.get(root + '/script')).json()
    assert document['episodes'][0]['scenes'][0]['shots'][0]['blocks'][0]['text'] == '😀小舟看向林舟。'
    assert (await client.put(root + '/script', json={**payload, 'expected_revision': 1})).status_code == 409
    archive = await client.get(root + '/snapshot')
    assert archive.is_success, archive.text
    response = await client.post(PREFIX + '/projects/snapshot-imports', files={'file': ('settings.zip', BytesIO(archive.content), 'application/zip')})
    assert response.is_success, response.text
    copied = PREFIX + '/projects/' + response.json()['project']['id']
    definitions = (await client.get(copied + '/settings')).json()
    assert definitions[0]['title'] == '小舟' and definitions[0]['card_id'] is None
    mention = (await client.get(copied + '/script')).json()['episodes'][0]['scenes'][0]['shots'][0]['blocks'][0]['mentions'][0]
    assert mention['setting_id'] == definitions[0]['id'] != a['id']

async def test_stale_impact_wrong_kind_and_owner_isolation(paired_clients):
    client, other = paired_clients
    root = await project(client)
    a = await setting(client, root)
    c = await card(client)
    impact = (await client.get(root + '/settings/' + a['id'] + '/impact', params={'card_id': c['id']})).json()
    await client.put(root + '/settings/' + a['id'], json={'title': '新名', 'design': '', 'expected_revision': 0})
    fresh = (await client.get(root + '/settings')).json()[0]
    response = await link(client, root, fresh, c, token=impact['confirmation'])
    assert response.status_code == 409
    wrong = await card(client, 'prop')
    assert (await link(client, root, fresh, wrong)).status_code == 422
    assert (await other.get(root + '/settings')).status_code == 404
    other_root = await project(other)
    own = await setting(other, other_root)
    assert (await other.get(other_root + '/settings/' + own['id'] + '/impact', params={'card_id': c['id']})).status_code == 404
    assert (await client.get(root + '/settings')).json()[0]['card_id'] is None

async def test_sync_rollback_and_impact_scope_are_atomic(application):
    _, client, _ = application
    first, second = await project(client, '甲'), await project(client, '乙')
    a, b, c = await setting(client, first, title='甲'), await setting(client, second, title='乙'), await card(client, title='甲')
    response = await link(client, first, a, c)
    assert response.is_success, response.text
    a = response.json()['setting']
    impact = (await client.get(first + '/settings/' + a['id'] + '/impact')).json()
    # Confirmation must be reissued if another project joins the same card.
    assert (await link(client, second, b, c)).is_success
    response = await client.put(first + '/settings/' + a['id'], json={'title': '不应保存', 'design': '',
        'expected_revision': a['revision'], 'confirmation': impact['confirmation']})
    assert response.status_code == 409
    assert (await client.get(PREFIX + '/asset-cards/' + c['id'])).json()['title'] == '甲'
    ids = [str(uuid4()) for _ in range(4)]
    response = await client.put(first + '/script', json={'expected_revision': 0, 'episodes': [{'id': ids[0], 'title': '集', 'scenes': [
        {'id': ids[1], 'title': '场', 'shots': [{'id': ids[2], 'title': '镜', 'blocks': [
            {'id': ids[3], 'text': '甲' + '雨' * 11999, 'separator': '',
             'mentions': [{'setting_id': a['id'], 'start': 0, 'end': 1}]}]}]}]}]})
    assert response.is_success, response.text
    before_script = (await client.get(first + '/script')).json()
    before_card = (await client.get(PREFIX + '/asset-cards/' + c['id'])).json()
    before_settings = [(await client.get(root + '/settings')).json() for root in (first, second)]
    impact = (await client.get(first + '/settings/' + a['id'] + '/impact')).json()
    response = await client.put(first + '/settings/' + a['id'], json={'title': '两个字', 'design': '',
        'expected_revision': a['revision'], 'confirmation': impact['confirmation']})
    assert response.status_code == 422
    assert (await client.get(first + '/script')).json() == before_script
    assert (await client.get(PREFIX + '/asset-cards/' + c['id'])).json() == before_card
    assert [(await client.get(root + '/settings')).json() for root in (first, second)] == before_settings
