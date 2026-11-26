import json
import sqlite3
from io import BytesIO
from uuid import uuid4

import pytest
from pydantic import ValidationError
from fpl_visual.workshop.schemas.creative_workflow import ScriptShot
from fpl_visual.workshop.script_blocks import split_script_text
from fpl_visual.workshop.storage.script_block_upgrade import upgrade_script_blocks


def test_lossless_classification_and_stable_ids():
    identity = str(uuid4())
    text = '  开场\r\n\r\n红莉栖：墙、门、屋顶。\n冈部（惊讶）：啊，袖子！\n声音：木块与衣料，音乐停半拍。\n背景音乐：木琴\n'
    blocks = split_script_text(text, identity)
    assert [b['kind'] for b in blocks] == ['narrative', 'dialogue', 'dialogue', 'sound', 'music']
    assert blocks == split_script_text(text, identity)
    shot = ScriptShot(id=identity, title='开场', text=text)
    assert shot.text == text
    assert ScriptShot.model_validate(shot.model_dump()).text == text
    assert shot.blocks[2].speaker_name == '冈部'
    assert ScriptShot(id=identity, title='空', text=' \n\n').text == ' \n\n'


def test_blocks_are_the_text_source_and_bounded():
    shot = ScriptShot(id=str(uuid4()), title='镜头', text='不会成为第二个编辑源', blocks=[])
    assert shot.text == ''
    with pytest.raises(ValidationError):
        ScriptShot(id=str(uuid4()), title='镜头', blocks=[{'id':str(uuid4()),'text':'a'*12000}])


def test_explicit_upgrade_persists_without_revising_provenance(tmp_path):
    path = tmp_path / 'upgrade.db'
    shot_id = str(uuid4())
    episodes = [{'id':str(uuid4()),'title':'集','scenes':[{'id':str(uuid4()),'title':'场','shots':[{'id':shot_id,'title':'镜','text':'甲：你好\n声音：雨声'}]}]}]
    with sqlite3.connect(path) as db:
        db.execute('CREATE TABLE visual_scripts(project_id TEXT, episodes TEXT, revision INTEGER)')
        db.execute('INSERT INTO visual_scripts VALUES (?,?,?)', ('project', json.dumps(episodes), 9))
    upgrade_script_blocks(path)
    with sqlite3.connect(path) as db:
        first = db.execute('SELECT episodes,revision FROM visual_scripts').fetchone()
    stored = json.loads(first[0])[0]['scenes'][0]['shots'][0]
    assert 'blocks' in stored and 'text' not in stored and first[1] == 9
    assert stored['id'] == shot_id
    upgrade_script_blocks(path)
    with sqlite3.connect(path) as db:
        assert db.execute('SELECT episodes,revision FROM visual_scripts').fetchone() == first


async def test_block_save_bindings_cas_and_archive_boundary(application):
    _, client, _ = application
    project = (await client.post('/v1/visual-workshop/projects', json={'title':'Block 测试','kind':'canvas'})).json()
    root = '/v1/visual-workshop/projects/' + project['id']
    actor = (await client.post('/v1/visual-workshop/asset-cards', json={'title':'角色甲','kind':'character'})).json()
    assert (await client.put(root+'/canvas', json={'expected_revision':0,'nodes':[],'project_card_ids':[actor['id']]})).is_success
    block = {'id':str(uuid4()),'kind':'dialogue','speaker_card_id':actor['id'],'speaker_name':'角色甲','text':'角色甲：你好','separator':'\n'}
    episodes = [{'id':str(uuid4()),'title':'集','scenes':[{'id':str(uuid4()),'title':'场','character_card_ids':[actor['id']],'shots':[{'id':str(uuid4()),'title':'镜','blocks':[block]}]}]}]
    saved = await client.put(root+'/script',json={'expected_revision':0,'episodes':episodes})
    assert saved.is_success, saved.text
    assert saved.json()['episodes'][0]['scenes'][0]['shots'][0]['text'] == '角色甲：你好\n'
    assert (await client.put(root+'/script',json={'expected_revision':0,'episodes':episodes})).status_code == 409
    invalid = json.loads(json.dumps(episodes));invalid[0]['scenes'][0]['prop_card_ids']=[actor['id']]
    assert (await client.put(root+'/script',json={'expected_revision':1,'episodes':invalid})).status_code == 422
    invalid[0]['scenes'][0]['prop_card_ids']=[str(uuid4())]
    assert (await client.put(root+'/script',json={'expected_revision':1,'episodes':invalid})).status_code == 422
    snapshot = await client.get(root+'/snapshot');assert snapshot.is_success, snapshot.text
    copied = await client.post('/v1/visual-workshop/projects/snapshot-imports',files={'file':('blocks.zip',BytesIO(snapshot.content),'application/zip')})
    assert copied.is_success, copied.text
    assert any(w['field']=='script.episodes.scenes' for w in copied.json()['warnings'])
    result = (await client.get('/v1/visual-workshop/projects/'+copied.json()['project']['id']+'/script')).json()
    scene=result['episodes'][0]['scenes'][0]
    assert scene['character_card_ids']==[]
    assert scene['shots'][0]['blocks'][0]['speaker_card_id'] is None
    assert scene['shots'][0]['text']=='角色甲：你好\n'


def test_legacy_line_limits_and_unusual_whitespace_are_lossless():
    identity = str(uuid4())
    for text in ['开场\n\u3000\n甲：你好', '甲：你好\n' * 400]:
        shot = ScriptShot(id=identity, title='镜头', text=text)
        assert shot.text == text
        assert len(shot.blocks) <= 200
    with pytest.raises(ValidationError):
        ScriptShot.model_validate({'title': '无标识', 'text': '原文'})
    with pytest.raises(ValidationError):
        ScriptShot.model_validate({'id': identity, 'title': '非文本', 'text': 3})
