"""Ephemeral, account-scoped desktop interaction. Never mutates project content."""
import hmac
import re
import time
from uuid import uuid4
from fastapi import HTTPException, Request

PREFIX = '/v1/visual-workshop/interaction'
TERMINAL = {'completed', 'cancelled', 'failed', 'expired'}

class InteractionBroker:
    def __init__(self):
        self.commands = {}
        self.desktop_seen = 0

    def prune(self):
        now = time.monotonic()
        for key, item in list(self.commands.items()):
            if now > item['expires'] + 60:
                del self.commands[key]
            elif now > item['expires'] and item['status'] not in TERMINAL:
                item['status'] = 'expired'
                item['error'] = '选取已超时，请重新选取'

    def create(self, owner, kind, project_id=None):
        self.prune()
        if time.monotonic() - self.desktop_seen > 8:
            raise HTTPException(409, '桌面应用未连接，请先启动视觉创作工坊桌面版')
        if kind not in {'wake', 'pick'}:
            raise HTTPException(422, 'invalid_interaction_kind')
        if project_id is not None and (not isinstance(project_id, str) or not re.fullmatch(r'[\w-]{1,128}', project_id)):
            raise HTTPException(422, 'invalid_project_id')
        if any(c['status'] not in TERMINAL for c in self.commands.values()):
            raise HTTPException(409, '应用中已有选取请求，请完成或取消后再试')
        item = dict(id=str(uuid4()), owner=owner, kind=kind, project_id=project_id,
                    status='queued', expires=time.monotonic()+120, window=None)
        self.commands[item['id']] = item
        return self.public(item)

    def get(self, owner, key):
        self.prune()
        item = self.commands.get(key)
        if not item or item['owner'] != owner:
            raise HTTPException(404, 'interaction_not_found')
        return item

    @staticmethod
    def public(item):
        return {k: v for k, v in item.items() if k not in {'owner', 'expires', 'window'}}

    def finish(self, owner, key, window, reference=None, cancelled=False):
        item = self.get(owner, key)
        if item['status'] in TERMINAL:
            return self.public(item)
        if item['window'] != window:
            raise HTTPException(409, 'interaction_window_changed')
        if reference is not None:
            if not isinstance(reference, dict) or not isinstance(reference.get('target'), dict):
                raise HTTPException(422, 'project_object_required')
            target = reference['target']
            required = ['project_resource', 'project_id', 'element_kind', 'element_id']
            if target.get('project_resource') != 'visual' or any(not isinstance(target.get(k), str) or not 0 < len(target[k]) <= 128 for k in required):
                raise HTTPException(422, 'invalid_object_reference')
            if item['project_id'] and target['project_id'] != item['project_id']:
                raise HTTPException(409, 'selected_project_changed')
            item['reference'] = dict(name=str(reference.get('name', '对象'))[:200],
                value=str(reference.get('value', ''))[:2000], target={k: target[k] for k in required},
                application='视觉创作工坊')
            item['reference']['target']['unsaved'] = bool(target.get('unsaved'))
            if isinstance(target.get('parent_id'), str):
                item['reference']['target']['parent_id'] = target['parent_id'][:128]
        item['status'] = 'cancelled' if cancelled else 'completed'
        return self.public(item)


def install_interactions(app, actor, launch_secret):
    broker = InteractionBroker()
    app.state.interactions = broker

    @app.post(PREFIX)
    async def create(request: Request):
        body = await request.json()
        return broker.create(actor(request).user_id, body.get('kind'), body.get('project_id'))

    @app.get(PREFIX + '/requests/{key}')
    async def status(key: str, request: Request):
        return broker.public(broker.get(actor(request).user_id, key))

    @app.post(PREFIX + '/requests/{key}/cancel')
    async def cancel(key: str, request: Request):
        item = broker.get(actor(request).user_id, key)
        if item['status'] not in TERMINAL:
            item['status'] = 'cancelled'
        return broker.public(item)

    @app.post(PREFIX + '/window')
    async def window(request: Request):
        owner = actor(request).user_id
        if 'FPLDesktop/visual-workshop' not in request.headers.get('user-agent', ''):
            raise HTTPException(409, 'desktop_window_required')
        body = await request.json()
        window_id = body.get('window')
        if not isinstance(window_id, str) or not 1 <= len(window_id) <= 100:
            raise HTTPException(422, 'window_id_required')
        broker.prune()
        if body.get('request'):
            return broker.finish(owner, body['request'], window_id, body.get('reference'), body.get('cancelled', False))
        for item in broker.commands.values():
            if item['owner'] == owner and item['status'] == 'ready' and item['kind'] == 'pick':
                if item['window'] not in {None, window_id}:
                    continue
                item['window'] = window_id
                return broker.public(item)
        return {'status': 'idle'}

    def desktop_auth(request):
        if not launch_secret or not hmac.compare_digest(request.headers.get('x-fpl-control', ''), launch_secret):
            raise HTTPException(401, 'desktop_control_required')

    @app.get('/__desktop/interaction')
    async def desktop_poll(request: Request):
        desktop_auth(request)
        broker.desktop_seen = time.monotonic()
        broker.prune()
        return next((broker.public(c) for c in broker.commands.values() if c['status'] == 'queued'), {'status':'idle'})

    @app.post('/__desktop/interaction')
    async def desktop_ack(request: Request):
        desktop_auth(request)
        body = await request.json()
        item = broker.commands.get(body.get('id'))
        if item and item['status'] == 'queued':
            item['status'] = ('failed' if body.get('error') else 'completed' if item['kind']=='wake' else 'ready')
            if body.get('error'):
                item['error'] = '应用尚有未保存内容或无法打开目标项目，请在应用中处理后重试'
        return {'ok':True}
