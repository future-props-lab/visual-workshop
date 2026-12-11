"""Named subject bindings persist independently of card titles and protect CAS."""
from io import BytesIO
from uuid import uuid4


async def test_named_bindings_roundtrip_validation_conflict_and_snapshot(application):
    _, client, _ = application
    project = (await client.post('/v1/visual-workshop/projects', json={'title': '绑定验收', 'kind': 'canvas'})).json()
    root = '/v1/visual-workshop/projects/' + project['id']
    cards = {}
    for kind in ('character', 'scene', 'prop'):
        response = await client.post('/v1/visual-workshop/asset-cards', json={'kind': kind, 'title': kind + '外观变体'})
        assert response.is_success, response.text
        cards[kind] = response.json()['id']
    scene = {'id': str(uuid4()), 'title': '实验室', 'characters': '冈部', 'props': '手机',
             'scene_card_id': cards['scene'], 'character_bindings': {'冈部': cards['character']},
             'prop_bindings': {'手机': cards['prop']}, 'shots': []}
    payload = {'expected_revision': 0, 'episodes': [{'id': str(uuid4()), 'title': '第一集', 'scenes': [scene]}]}
    # A binding must still respect project membership, even via a named map.
    assert (await client.put(root + '/script', json=payload)).status_code == 422
    response = await client.put(root + '/canvas', json={'expected_revision': 0, 'nodes': [], 'project_card_ids': list(cards.values())})
    assert response.is_success, response.text
    response = await client.put(root + '/script', json=payload)
    assert response.is_success, response.text
    stored = response.json()
    saved = stored['episodes'][0]['scenes'][0]
    assert saved['character_bindings'] == {'冈部': cards['character']}
    assert saved['prop_bindings'] == {'手机': cards['prop']}
    assert saved['character_card_ids'] == [cards['character']]
    assert saved['prop_card_ids'] == [cards['prop']]
    assert (await client.get(root + '/script')).json() == stored
    assert (await client.put(root + '/script', json=payload)).status_code == 409
    payload['expected_revision'] = 1
    scene['prop_bindings'] = {'手机': cards['character']}
    assert (await client.put(root + '/script', json=payload)).status_code == 422
    assert (await client.get(root + '/script')).json() == stored
    snapshot = await client.get(root + '/snapshot')
    assert snapshot.is_success, snapshot.text
    copied = await client.post('/v1/visual-workshop/projects/snapshot-imports',
                              files={'file': ('bindings.zip', BytesIO(snapshot.content), 'application/zip')})
    assert copied.is_success, copied.text
    imported = (await client.get('/v1/visual-workshop/projects/' + copied.json()['project']['id'] + '/script')).json()
    imported_scene = imported['episodes'][0]['scenes'][0]
    assert imported_scene['character_bindings'] == imported_scene['prop_bindings'] == {}
    assert imported_scene['scene_card_id'] is None
    assert imported_scene['characters'] == '冈部'
