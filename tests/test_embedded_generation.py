"""Real in-process task/resource handoff; only the paid provider is simulated."""

import asyncio
from io import BytesIO

import httpx
from PIL import Image
import pytest

from fpl_visual.embedded import prepare
from fpl_visual.gateway import create_app


@pytest.mark.asyncio
async def test_embedded_generation_uses_durable_core_receipt_and_imports_bytes(tmp_path):
    host = prepare(tmp_path / 'app', 19366)
    app = create_app(tmp_path/'app',port=19366,run_worker=False,embedded_core=host,
                     launch_secret='isolated-launch-secret-for-generation')
    async with app.router.lifespan_context(app):
        runtime = host.app.state.runtime
        calls = []

        async def provider(task, request, connection, emit, scratch):
            calls.append(request.request_id)
            output = BytesIO();Image.new('RGB',(24,24),'red').save(output,'PNG')
            resource = runtime.resources.put(output.getvalue(),'fixture.png','image/png',request.application_id)
            return {'resources':[resource]}
        runtime.models.execute = provider
        async with httpx.AsyncClient(transport=httpx.ASGITransport(app=app),base_url='http://127.0.0.1:19366',
                                     headers={'Origin':'http://127.0.0.1:19366'}) as client:
            response = await client.post('/__desktop/session',headers={'x-fpl-launch':'isolated-launch-secret-for-generation'})
            assert response.status_code == 200,response.text
            client.headers['X-CSRF-Token'] = client.cookies['dsh_visual_workshop_csrf']
            response = await client.post('/v1/core/model-providers',json={
                'name':'Isolated image provider','kind':'volcengine_image','base_url':'https://example.test',
                'api_key':'synthetic-fixture-secret','expected_catalog_revision':0})
            assert response.status_code == 200,response.text
            provider_id = response.json()['provider']['id']
            response = await client.post(f'/v1/core/model-providers/{provider_id}/models',json={
                'slug':'doubao-seedream-4-5-251128','label':'Fixture image','capabilities':['image_generation'],
                'categories':[],'enabled':True,'expected_catalog_revision':1})
            assert response.status_code == 200,response.text
            options = await client.get('/v1/visual-workshop/generation-options')
            assert options.status_code == 200,options.text
            model = options.json()['models'][0]['id']
            created = await client.post('/v1/visual-workshop/projects',json={'title':'Embedded generation','kind':'canvas'})
            assert created.status_code == 200,created.text
            project = '/v1/visual-workshop/projects/'+created.json()['id']
            state = app.state.components['visual'].state
            await state.reference_delivery.process_once()
            submitted = await client.post(project+'/generation-tasks',json={
                'kind':'image','model_id':model,'prompt':'fixture red square','size':'2048x2048'})
            assert submitted.status_code == 200,submitted.text
            access = app.state.owner_access
            models = (await app.state.components['models'].state.for_owner(access.owner_id)).state
            for _ in range(20):
                await state.reference_delivery.process_once()
                await state.generation_runner.process_once()
                await models.dispatcher.process_once()
                await asyncio.sleep(.02)
                canvas = await client.get(project+'/canvas')
                if canvas.json()['nodes']:
                    break
            assert canvas.status_code == 200,canvas.text
            assert len(canvas.json()['nodes']) == 1,canvas.text
            assert calls and len(calls) == 1
