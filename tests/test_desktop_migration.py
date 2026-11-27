"""Public migration integration: original state stays intact and the copy opens."""

import json
import httpx
from pathlib import Path

import pytest
from fastapi.testclient import TestClient
from fpl_core import CoreHost, CoreOptions

from fpl_visual.desktop_migration import migrate, reconcile_owner
from fpl_visual.embedded import prepare
from fpl_visual.gateway import create_app
from fpl_visual.owner_access import OwnerAccess, atomic_json
from fpl_visual.service import initialize


@pytest.mark.asyncio
@pytest.mark.twp('embedded-desktop.migration')
@pytest.mark.parametrize('legacy_mapping', [True, False])
async def test_offline_copy_preserves_identity_resources_and_is_idempotent(tmp_path, monkeypatch, request, legacy_mapping):
    source, core_source, target = (tmp_path / name for name in ['app-source','core-source','desktop'])
    initialize(source)
    legacy_owner = OwnerAccess(source).owner_id
    (source / 'visual/kept.txt').write_text('original project attachment')
    host = CoreHost(CoreOptions('visual-workshop','Test product',core_source,identity_id='dsh-visual-workshop',origin='http://127.0.0.1:19366'))
    registration = host.provision_product()
    expected_owner = legacy_owner if legacy_mapping else registration['account_id']
    atomic_json(source / 'identity.json', {**registration, **({'legacy_owner_id':legacy_owner} if legacy_mapping else {})})
    source_app = create_app(source,port=19366,run_worker=False,embedded_core=host,
        launch_secret='source-isolated-launch-secret-123456')
    async with source_app.router.lifespan_context(source_app):
        token, _ = host.accounts.issue(host.accounts.initial['id'])
        hello = await host.call(token,'hello',{'protocol':1})
        resource = await host.call(token,'resource.put',{'name':'kept','mime_type':'text/plain','data_base64':'aGVsbG8='})
        atomic_json(source / 'core.json', {'id':hello['bridge_id'],'token':'source-bridge-not-copied'})
        async with httpx.AsyncClient(transport=httpx.ASGITransport(app=source_app),base_url='http://127.0.0.1:19366',headers={'Origin':'http://127.0.0.1:19366'}) as client:
            assert (await client.post('/__desktop/session',headers={'x-fpl-launch':'source-isolated-launch-secret-123456'})).status_code == 200
            client.headers['X-CSRF-Token'] = client.cookies['dsh_visual_workshop_csrf']
            body = {'title':'Preserved desktop project','kind':'canvas'}
            created = await client.post('/v1/visual-workshop/projects', json=body)
            assert created.status_code in {200,201}, created.text
            project_id = created.json()['id']
    original = (source / 'identity.json').read_bytes()
    with monkeypatch.context() as patch:
        def interrupted(*args, **kwargs):
            raise RuntimeError('isolated transform interruption')
        patch.setattr('fpl_visual.embedded.prepare', interrupted)
        with pytest.raises(RuntimeError, match='interruption'):
            migrate(source,core_source,target,port=19366)
    assert not target.exists()
    # A resumed original service must not change the captured import on retry.
    (source / 'visual/kept.txt').write_text('source changed after snapshot')
    receipt = migrate(source,core_source,target,port=19366)
    assert receipt['status'] == 'completed'
    assert (source / 'identity.json').read_bytes() == original
    assert (target / 'visual/kept.txt').read_text() == 'original project attachment'
    assert json.loads((target/'identity.json').read_text())['mode'] == 'embedded'
    assert json.loads((target/'identity.json').read_text())['legacy_owner_id'] == expected_owner
    assert receipt['accounts'][registration['account_id']] == expected_owner
    descriptor = json.loads((target/'identity.json').read_text())
    descriptor['legacy_owner_id'] = 'wrong-owner-simulated-regression'
    atomic_json(target/'identity.json', descriptor)
    assert reconcile_owner(source, target) == {'reconciled':True, 'changed':True}
    assert reconcile_owner(source, target) == {'reconciled':True, 'changed':False}
    embedded = prepare(target,19366)
    secret = 'fresh-isolated-launch-secret-123456'
    application = create_app(target,port=19366,run_worker=False,embedded_core=embedded,launch_secret=secret)
    with TestClient(application,base_url='http://127.0.0.1:19366',headers={'Origin':'http://127.0.0.1:19366'}) as client:
        assert client.post('/__desktop/session',headers={'x-fpl-launch':secret}).status_code == 200
        assert client.get('/v1/auth/me').json()['user']['id'] == expected_owner
        assert client.get('/v1/core/resources').status_code == 200
        restored = client.get('/v1/visual-workshop/projects')
        assert restored.status_code == 200, restored.text
        assert project_id in restored.text
        assert resource['id'] in client.get('/v1/core/resources').text
    (target/'visual/new-write.txt').write_text('new target data')
    assert migrate(source,core_source,target,port=19366)['status'] == 'completed'
    assert (target/'visual/new-write.txt').read_text() == 'new target data'
    # Simulate a crash after atomic publication but before its final receipt.
    receipt_file = target.with_name(target.name+'-migration')/'receipt.json'
    saved = json.loads(receipt_file.read_text());saved['status']='verified';atomic_json(receipt_file,saved)
    assert migrate(source,core_source,target,port=19366)['status'] == 'completed'
    try:
        evidence = request.getfixturevalue('twp_evidence')
    except pytest.FixtureLookupError:
        return
    evidence.step('显式离线导出与转换中断恢复', '保留原件、首次快照、账号与附件，来源后续写入未混入')
    evidence.step('打开迁移副本并再次迁移', '产品身份映射正确，公共资源可访问，目标新写入保留')
    evidence.step('原子发布后中断恢复', '核验目标标识后完成回执，不重复导入')
    evidence.attach(receipt_file, mime='application/json')
