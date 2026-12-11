"""Freeze editor inputs independently of provider requests and mutable drafts."""

SQL = """
ALTER TABLE visual_generation_tasks ADD COLUMN input_revision JSON;
ALTER TABLE visual_node_outputs ADD COLUMN input_revision JSON;
"""
