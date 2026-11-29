"""Transactional project definitions and bidirectional account-card text synchronization."""
import hashlib
import json
import re
from sqlalchemy import select, text, func
from fpl_visual.runtime.project_errors import ProjectResourceError
from fpl_visual.workshop.projects import Projects
from fpl_visual.workshop.storage.models import (
    VisualProjectSetting, VisualAssetCard, VisualWorkshopProject, VisualScript,
)
from fpl_visual.workshop.schemas.creative_workflow import CardData, ScriptOut
from fpl_visual.workshop.schemas.project_settings import (
    ProjectSettingOut, SettingImpact, SettingImpactItem, SettingAssociationResult,
)
from fpl_visual.workshop.script_blocks import stored_episodes


def out(row):
    return ProjectSettingOut(id=row.id, project_id=row.project_id, kind=row.kind,
                             title=row.title, design=row.design, card_id=row.card_id,
                             revision=row.revision)


def units(value):
    return len(value.encode('utf-16-le')) // 2


def cut(value, start, end=None):
    try:
        return value.encode('utf-16-le')[start * 2:None if end is None else end * 2].decode('utf-16-le')
    except UnicodeError:
        raise ProjectResourceError('正文标签不能拆分 Unicode 字符', 'visual_setting_mention', 422) from None


def rewrite_mentions(block, settings):
    """Replace only identified tokens; ordinary prose remains untouched."""
    cursor, result, mentions = 0, '', []
    for mention in sorted(block.mentions, key=lambda m: m.start):
        if mention.start < cursor or mention.end <= mention.start or mention.end > units(block.text):
            raise ProjectResourceError('正文设定标签范围无效', 'visual_setting_mention', 422)
        setting = settings.get(mention.setting_id)
        if setting is None:
            raise ProjectResourceError('正文引用的项目设定不存在', 'visual_setting_reference', 422)
        result += cut(block.text, cursor, mention.start)
        start = units(result)
        result += setting.title
        mentions.append(mention.model_copy(update={'start': start, 'end': units(result)}))
        cursor = mention.end
    block.text = result + cut(block.text, cursor)
    block.mentions = mentions


def rewrite_speaker(block, settings):
    if not block.speaker_setting_id:
        return
    setting = settings.get(block.speaker_setting_id)
    if block.kind not in ('dialogue', 'monologue') or setting is None or setting.kind != 'character':
        raise ProjectResourceError('对白和内心独白只能绑定本项目角色', 'visual_script_speaker', 422)
    old = block.speaker_name
    prefix = re.match(r'^(\s*)([^：:\r\n]{1,120})([：:])([ \t]*)', block.text)
    if old and old != setting.title and prefix and (prefix[2].strip() == old or re.sub(r'[（(].*$', '', prefix[2]).strip() == old):
        before = units(block.text[:prefix.end()])
        next_prefix = prefix[1] + prefix[2].replace(old, setting.title, 1) + prefix[3] + prefix[4]
        shift = units(next_prefix) - before
        block.text = next_prefix + block.text[prefix.end():]
        block.mentions = [mention.model_copy(update={'start': mention.start + shift, 'end': mention.end + shift})
                          for mention in block.mentions if mention.start >= before]
    block.speaker_name = setting.title
    block.speaker_card_id = setting.card_id


class ProjectSettings:
    def __init__(self, session, owner):
        self.session, self.owner = session, owner
        self.projects = Projects(session, owner)

    async def rows(self, project_id):
        await self.projects.row(project_id)
        return list(await self.session.scalars(select(VisualProjectSetting).where(
            VisualProjectSetting.project_id == project_id).order_by(VisualProjectSetting.id)))

    async def list(self, project_id):
        return [out(row) for row in await self.rows(project_id)]

    async def row(self, project_id, setting_id):
        await self.projects.row(project_id)
        row = await self.session.get(VisualProjectSetting, setting_id, populate_existing=True)
        if row is None or row.project_id != project_id:
            raise ProjectResourceError('项目设定不存在')
        return row

    async def card_row(self, card_id):
        row = await self.session.get(VisualAssetCard, card_id, populate_existing=True)
        if row is None or row.owner_user_id != self.owner:
            raise ProjectResourceError('设定卡不存在')
        return row

    async def impact(self, project_id=None, setting_id=None, card_id=None):
        from fpl_visual.workshop.storage.creative_records import card_out
        setting = await self.row(project_id, setting_id) if setting_id else None
        identity = card_id or (setting.card_id if setting else None)
        card = await self.card_row(identity) if identity else None
        affected = list((await self.session.execute(select(VisualProjectSetting, VisualWorkshopProject.title)
            .join(VisualWorkshopProject, VisualProjectSetting.project_id == VisualWorkshopProject.id)
            .where(VisualWorkshopProject.owner_user_id == self.owner,
                   VisualProjectSetting.card_id == identity))).all()) if identity else []
        if setting and all(item.id != setting.id for item, _ in affected):
            project = await self.projects.row(project_id)
            affected.append((setting, project.title))
        affected.sort(key=lambda item: item[0].id)
        # Include the selected setting, the target card and all affected revisions.
        # A newly linked peer invalidates a previously displayed confirmation too.
        facts = [self.owner, out(setting).model_dump() if setting else None,
                 [card.id, card.revision] if card else None,
                 [[item.id, item.revision, item.card_id, title] for item, title in affected]]
        token = hashlib.sha256(json.dumps(facts, sort_keys=True).encode()).hexdigest()
        return SettingImpact(confirmation=token, setting=out(setting) if setting else None,
            card=card_out(card) if card else None,
            affected=[SettingImpactItem(id=item.id, project_id=item.project_id,
                project_title=title, title=item.title, revision=item.revision) for item, title in affected])

    def check(self, row, revision):
        if row.revision != revision:
            raise ProjectResourceError('项目设定已更新，请保留草稿并重新核对', 'visual_setting_conflict', 409)

    @staticmethod
    def confirm(impact, token):
        if not token or impact.confirmation != token:
            raise ProjectResourceError('关联内容或影响范围已变化，请重新确认覆盖', 'visual_setting_confirmation', 409)

    async def begin(self):
        await self.session.rollback()
        await self.session.execute(text('BEGIN IMMEDIATE'))

    async def create(self, project_id, body):
        await self.begin()
        try:
            await self.projects.row(project_id)
            count = await self.session.scalar(select(func.count()).select_from(VisualProjectSetting)
                .where(VisualProjectSetting.project_id == project_id))
            if count >= 500:
                raise ProjectResourceError('每个项目最多 500 项设定', 'visual_setting_limit', 409)
            row = VisualProjectSetting(project_id=project_id, **body.model_dump())
            self.session.add(row)
            await self.session.flush()
            value = out(row)
            await self.session.commit()
            return value
        except BaseException:
            await self.session.rollback()
            raise

    async def update(self, project_id, setting_id, body):
        await self.begin()
        try:
            row = await self.row(project_id, setting_id)
            self.check(row, body.expected_revision)
            changed = (row.title, row.design) != (body.title, body.design)
            if changed and row.card_id:
                impact = await self.impact(project_id, setting_id)
                self.confirm(impact, body.confirmation)
                card = await self.card_row(row.card_id)
                if card.data.get('archived'):
                    raise ProjectResourceError('关联卡已归档，请先解除关联', 'visual_setting_archived', 409)
                card.data = {**card.data, 'title': body.title, 'design': body.design}
                card.revision += 1
                await self.synchronize(card)
            elif changed:
                row.title, row.design = body.title, body.design
                row.revision += 1
                await self.rewrite_scripts({row.id: row})
            await self.session.flush()
            value = out(row)
            await self.session.commit()
            return value
        except BaseException:
            await self.session.rollback()
            raise

    async def associate(self, project_id, setting_id, body):
        from fpl_visual.workshop.storage.creative_records import card_out
        await self.begin()
        try:
            row = await self.row(project_id, setting_id)
            self.check(row, body.expected_revision)
            card = None
            if body.action == 'unlink':
                row.card_id = None
                row.revision += 1
            else:
                if body.action == 'create':
                    count = await self.session.scalar(select(func.count()).select_from(VisualAssetCard)
                        .where(VisualAssetCard.owner_user_id == self.owner))
                    if count >= 500:
                        raise ProjectResourceError('设定库最多 500 张卡', 'visual_card_limit', 409)
                    card = VisualAssetCard(owner_user_id=self.owner,
                        data=CardData(kind=row.kind, title=row.title, design=row.design).model_dump(),
                        media_projects={})
                    self.session.add(card)
                    await self.session.flush()
                else:
                    if not body.card_id:
                        raise ProjectResourceError('请选择设定卡', 'visual_setting_card', 422)
                    impact = await self.impact(project_id, setting_id, body.card_id)
                    self.confirm(impact, body.confirmation)
                    card = await self.card_row(body.card_id)
                    if card.data['kind'] != row.kind or card.data.get('archived'):
                        raise ProjectResourceError('请选择未归档的同类型设定卡', 'visual_setting_card', 422)
                    if body.direction == 'setting_to_card':
                        card.data = {**card.data, 'title': row.title, 'design': row.design}
                        card.revision += 1
                row.card_id = card.id
                row.revision += 1
                # Joining a card also adds it to the project workbench atomically.
                canvas = await self.projects.canvas_row(project_id)
                if card.id not in (canvas.project_card_ids or []):
                    canvas.project_card_ids = [*(canvas.project_card_ids or []), card.id]
                    canvas.revision += 1
                await self.session.flush()
                await self.synchronize(card)
            await self.rewrite_scripts({row.id: row})
            await self.session.flush()
            value = SettingAssociationResult(setting=out(row), card=card_out(card) if card else None)
            await self.session.commit()
            return value
        except BaseException:
            await self.session.rollback()
            raise

    async def synchronize(self, card):
        rows = list(await self.session.scalars(select(VisualProjectSetting)
            .join(VisualWorkshopProject, VisualProjectSetting.project_id == VisualWorkshopProject.id)
            .where(VisualWorkshopProject.owner_user_id == self.owner, VisualProjectSetting.card_id == card.id)))
        changed = {}
        for row in rows:
            if (row.title, row.design) != (card.data['title'], card.data.get('design', '')):
                row.title, row.design = card.data['title'], card.data.get('design', '')
                row.revision += 1
                changed[row.id] = row
        await self.rewrite_scripts(changed)

    async def rewrite_scripts(self, changed):
        for project_id in {row.project_id for row in changed.values()}:
            row = await self.session.get(VisualScript, project_id)
            if row is None:
                continue
            document = ScriptOut(episodes=row.episodes, revision=row.revision)
            all_settings = {item.id: item for item in await self.rows(project_id)}
            used = False
            for episode in document.episodes:
                for scene in episode.scenes:
                    for shot in scene.shots:
                        for block in shot.blocks:
                            if block.speaker_setting_id in changed:
                                rewrite_speaker(block, all_settings)
                                used = True
                            if any(m.setting_id in changed for m in block.mentions):
                                rewrite_mentions(block, all_settings)
                                used = True
            # Revalidate computed length/document limits before committing any part.
            try:
                document = ScriptOut.model_validate(document.model_dump())
            except ValueError:
                raise ProjectResourceError('同步后的镜头正文超过容量限制，请先缩减正文', 'visual_setting_text_limit', 422) from None
            if used:
                row.episodes = stored_episodes(document.episodes)
                row.revision += 1

    async def validate_script(self, project_id, body):
        settings = {row.id: row for row in await self.rows(project_id)}
        for episode in body.episodes:
            for scene in episode.scenes:
                for shot in scene.shots:
                    if any(identity not in settings for identity in shot.setting_ids):
                        raise ProjectResourceError('镜头引用的项目设定不存在或不属于当前项目', 'visual_setting_reference', 422)
                    for block in shot.blocks:
                        rewrite_speaker(block, settings)
                        if block.mentions:
                            rewrite_mentions(block, settings)
        # Hydrated names can change the computed limits.
        try:
            type(body).model_validate(body.model_dump())
        except ValueError:
            raise ProjectResourceError('引用设定后的镜头正文超过容量限制', 'visual_setting_text_limit', 422) from None
