"""Stable project definitions, independent of account design cards."""
SQL = """
CREATE TABLE visual_project_settings (
    id VARCHAR(36) PRIMARY KEY NOT NULL,
    project_id VARCHAR(36) NOT NULL REFERENCES visual_workshop_projects(id) ON DELETE CASCADE,
    kind VARCHAR(16) NOT NULL,
    title VARCHAR(120) NOT NULL,
    design TEXT NOT NULL DEFAULT '',
    card_id VARCHAR(36),
    revision INTEGER NOT NULL DEFAULT 0
);
CREATE INDEX ix_visual_project_settings_project_id ON visual_project_settings(project_id);
CREATE INDEX ix_visual_project_settings_card_id ON visual_project_settings(card_id);
"""
