"""Lossless, deterministic conversion of script text at the import boundary."""
import re
from uuid import UUID, uuid5


def split_script_text(text, shot_id):
    blocks = []
    namespace = UUID(shot_id)
    for index, line in enumerate(text.splitlines(keepends=True)):
        body = line.rstrip('\r\n')
        separator = line[len(body):]
        if len(blocks) == 200:
            # Bound the editor without dropping legacy text with many lines.
            blocks[-1]['text'] += blocks[-1]['separator'] + line
            blocks[-1].update(separator='', kind='narrative', speaker_name='')
            continue
        if not body.strip(' \t') and blocks:
            blocks[-1]['separator'] += body + separator
            continue
        kind, speaker = 'narrative', ''
        match = re.match(r'^\s*([^：:\r\n]{1,24})[：:]', body)
        if match:
            label = match[1].strip()
            if label in {'声音', '音效', '环境声'}:
                kind = 'sound'
            elif label in {'音乐', '背景音乐', '配乐', 'BGM'}:
                kind = 'music'
            elif label not in {'画面', '叙述', '旁白', '动作', '结尾', '说明', '镜头'}:
                kind = 'monologue' if re.search(r'[（(](?:内心独白|内心|心声|OS)[）)]', label, re.I) else 'dialogue'
                speaker = re.sub(r'[（(].*$', '', label)
        blocks.append(dict(id=str(uuid5(namespace, f'block:{index}')),
                           kind=kind, text=body, separator=separator, speaker_name=speaker))
    return blocks


def stored_episodes(episodes):
    """The full text is an output projection, not a second stored editor value."""
    result = []
    for episode in episodes:
        data = episode.model_dump()
        for scene in data['scenes']:
            for shot in scene['shots']:
                shot.pop('text', None)
        result.append(data)
    return result
