"""One-time conversion from episode/shot to episode/scene/shot; retain shot IDs.

Keep the document revision: the text and IDs referenced by existing productions
are unchanged. The registered schema version prevents old binaries reopening it.
"""

SQL = """
UPDATE visual_scripts
SET episodes = (
  SELECT json_group_array(json_set(json(e.value), '$.scenes', json_array(json_object(
    'id', lower(hex(randomblob(4))) || '-' || lower(hex(randomblob(2))) ||
          '-4' || substr(lower(hex(randomblob(2))), 2) ||
          '-8' || substr(lower(hex(randomblob(2))), 2) || '-' || lower(hex(randomblob(6))),
    'title', '待整理场景',
    'shots', json_extract(e.value, '$.scenes')
  ))))
  FROM json_each(visual_scripts.episodes) AS e
);
"""
