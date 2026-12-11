import time
import pytest
from fastapi import HTTPException
from fpl_visual.interaction import InteractionBroker, PREFIX


def test_reference_is_scoped_bounded_and_does_not_accept_another_project():
    broker=InteractionBroker()
    with pytest.raises(HTTPException, match='桌面应用未连接'):
        broker.create('alice','pick')
    broker.desktop_seen=time.monotonic()
    ticket=broker.create('alice','pick','project-a')
    item=broker.get('alice',ticket['id']);item.update(status='ready',window='window-a')
    with pytest.raises(HTTPException):broker.get('bob',ticket['id'])
    with pytest.raises(HTTPException):broker.create('alice','pick')
    ref={'name':'n'*300,'value':'v'*3000,'target':{'project_resource':'visual','project_id':'project-b','element_kind':'node','element_id':'node-1','unsaved':True}}
    with pytest.raises(HTTPException):broker.finish('alice',ticket['id'],'window-a',ref)
    ref['target']['project_id']='project-a'
    with pytest.raises(HTTPException):broker.finish('alice',ticket['id'],'window-b',ref)
    result=broker.finish('alice',ticket['id'],'window-a',ref)
    assert result['status']=='completed'
    assert len(result['reference']['name'])==200
    assert len(result['reference']['value'])==2000
    assert result['reference']['target']['unsaved'] is True
    assert 'owner' not in result and 'window' not in result
    assert broker.finish('alice',ticket['id'],'window-a',cancelled=True)['status']=='completed'


def test_expiry_releases_request_and_invalid_navigation_is_rejected():
    broker=InteractionBroker();broker.desktop_seen=time.monotonic()
    with pytest.raises(HTTPException):broker.create('alice','wake','../other')
    ticket=broker.create('alice','pick');broker.commands[ticket['id']]['expires']=time.monotonic()-1
    assert broker.get('alice',ticket['id'])['status']=='expired'
    assert broker.create('alice','wake')['status']=='queued'


@pytest.mark.asyncio
async def test_http_requires_owner_desktop_window_and_csrf(paired_application):
    app,clients,_,_=paired_application
    alice,bob=clients[:2]
    app.state.interactions.desktop_seen=time.monotonic()
    response=await alice.post(PREFIX,json={'kind':'pick'})
    assert response.status_code==200
    ticket=response.json();key=ticket['id']
    assert (await bob.get(PREFIX+'/requests/'+key)).status_code==404
    assert (await alice.post(PREFIX+'/window',json={'window':'one'})).status_code==409
    assert (await alice.post('/__desktop/interaction',json={'id':key})).status_code==401
    app.state.interactions.commands[key]['status']='ready'
    headers={'User-Agent':'FPLDesktop/visual-workshop'}
    assert (await alice.post(PREFIX+'/window',headers=headers,json={'window':'one'})).json()['id']==key
    assert (await bob.post(PREFIX+'/window',headers=headers,json={'window':'other'})).json()['status']=='idle'
    assert (await alice.post(PREFIX+'/requests/'+key+'/cancel')).json()['status']=='cancelled'
    assert (await alice.post(PREFIX+'/window',headers=headers,json={'window':'one'})).json()['status']=='idle'
    assert (await alice.post(PREFIX,json={'kind':'wake'},headers={'X-CSRF-Token':'wrong'})).status_code==403
