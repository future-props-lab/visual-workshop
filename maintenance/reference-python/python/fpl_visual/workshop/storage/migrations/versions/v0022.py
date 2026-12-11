"""Distinguish frozen full copies from design-only copies without changing old decisions."""

SQL = """
ALTER TABLE visual_project_copies ADD COLUMN copy_scope VARCHAR(24) NOT NULL DEFAULT 'full';
"""
