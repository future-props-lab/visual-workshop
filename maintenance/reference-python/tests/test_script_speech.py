"""Speech kinds bind to stable project characters, including rename and archive roundtrips."""
from uuid import uuid4
from io import BytesIO
import pytest
from test_project_settings import project, setting, card, link, PREFIX
from fpl_visual.workshop.script_blocks import split_script_text

@pytest.mark.parametrize('kind', ['dialogue', 'monologue'])
async def test_speech_character_binding_rename_and_card_changes(application, kind):
    _, client, _ = application
    root = await project(client)
    role = await setting(client, root)
    prop = await setting(client, root, 'prop', '蓝杯', '蓝色杯子')
    ids = [str(uuid4()) for _ in range(5)]
    text = '林舟：看着蓝杯，想着雨停。'
    position = text.index('蓝杯')
    payload = {'expected_revision': 0, 'episodes': [{'id': ids[0], 'title': '集', 'scenes': [
        {'id': ids[1], 'title': '场', 'shots': [{'id': ids[2], 'title': '镜', 'blocks': [
            {'id': ids[3], 'kind': kind, 'speaker_name': '林舟', 'speaker_setting_id': role['id'], 'text': text,
             'mentions': [{'setting_id': prop['id'], 'start': position, 'end': position + 2}]},
            {'id': ids[4], 'kind': 'dialogue', 'speaker_name': '林舟', 'text': '林舟：普通文字角色名保留。'}]}]}]}]}
    response = await client.put(root + '/script', json=payload)
    assert response.is_success, response.text
    assert response.json()['episodes'][0]['scenes'][0]['shots'][0]['blocks'][0]['speaker_setting_id'] == role['id']
    long_name = '林舟与很长的角色称呼'
    response = await client.put(root + '/settings/' + role['id'], json={'expected_revision': 0, 'title': long_name, 'design': role['design']})
    assert response.is_success, response.text
    role = response.json()
    document = (await client.get(root + '/script')).json()
    blocks = document['episodes'][0]['scenes'][0]['shots'][0]['blocks']
    assert blocks[0]['speaker_name'] == long_name
    assert blocks[0]['text'] == long_name + text[2:]
    assert blocks[0]['mentions'][0]['start'] == position + len(long_name) - 2
    assert blocks[1]['text'] == '林舟：普通文字角色名保留。'
    c = await card(client, title=long_name, design=role['design'])
    response = await link(client, root, role, c)
    assert response.is_success, response.text
    role = response.json()['setting']
    document = (await client.get(root + '/script')).json()
    assert document['episodes'][0]['scenes'][0]['shots'][0]['blocks'][0]['speaker_card_id'] == c['id']
    response = await client.post(root + '/settings/' + role['id'] + '/association', json={'action': 'unlink', 'expected_revision': role['revision']})
    assert response.is_success, response.text
    document = (await client.get(root + '/script')).json()
    block = document['episodes'][0]['scenes'][0]['shots'][0]['blocks'][0]
    assert block['speaker_card_id'] is None and block['speaker_setting_id'] == role['id']
    # Snapshot preserves the speaker's project reference but remaps its identity.
    archive = await client.get(root + '/snapshot')
    copied = await client.post(PREFIX + '/projects/snapshot-imports', files={'file': ('speech.zip', BytesIO(archive.content), 'application/zip')})
    assert copied.is_success, copied.text
    target = PREFIX + '/projects/' + copied.json()['project']['id']
    definitions = (await client.get(target + '/settings')).json()
    imported = (await client.get(target + '/script')).json()['episodes'][0]['scenes'][0]['shots'][0]['blocks'][0]
    imported_role = next(item for item in definitions if item['kind'] == 'character')
    assert imported['kind'] == kind and imported['speaker_setting_id'] == imported_role['id'] != role['id']
    assert imported['text'] == block['text']
    # A prop cannot be used as a speaker, and a narrative cannot have a speaker reference.
    payload['expected_revision'] = document['revision']
    original = payload['episodes'][0]['scenes'][0]['shots'][0]['blocks'][0]
    original['speaker_setting_id'] = prop['id']
    assert (await client.put(root + '/script', json=payload)).status_code == 422
    original['speaker_setting_id'] = role['id']
    original['kind'] = 'narrative'
    assert (await client.put(root + '/script', json=payload)).status_code == 422


def test_legacy_inner_monologue_import_preserves_original_text():
    source = '林舟（内心独白）：也许雨快停了。\n'
    blocks = split_script_text(source, str(uuid4()))
    assert blocks[0]['kind'] == 'monologue' and blocks[0]['speaker_name'] == '林舟'
    assert blocks[0]['text'] + blocks[0]['separator'] == source


def test_speaker_rename_preserves_qualifiers_spacing_and_inline_offsets():
    from types import SimpleNamespace
    from fpl_visual.workshop.schemas.creative_workflow import ScriptBlock
    from fpl_visual.workshop.project_settings import rewrite_speaker, units
    role_id, prop_id = str(uuid4()), str(uuid4())
    text = '  林舟（低声）: \t蓝杯'
    start = units(text[:text.index('蓝杯')])
    block = ScriptBlock(id=str(uuid4()), kind='monologue', text=text, speaker_name='林舟', speaker_setting_id=role_id,
        mentions=[{'setting_id': prop_id, 'start': start, 'end': start + 2}])
    role = SimpleNamespace(kind='character', title='林舟的新名字😀', card_id=None)
    rewrite_speaker(block, {role_id: role})
    assert block.text == '  林舟的新名字😀（低声）: \t蓝杯'
    assert block.mentions[0].start == units(block.text[:block.text.index('蓝杯')])
    previous = block.model_dump()
    rewrite_speaker(block, {role_id: role})
    assert block.model_dump() == previous
