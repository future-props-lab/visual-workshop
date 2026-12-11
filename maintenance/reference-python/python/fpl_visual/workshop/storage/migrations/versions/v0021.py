"""Keep copy requests bound to their frozen archive and import decision."""

SQL = """
CREATE TABLE visual_project_copies (
    owner_user_id VARCHAR(36) NOT NULL,
    request_id VARCHAR(36) NOT NULL,
    source_project_id VARCHAR(36) NOT NULL,
    batch_id VARCHAR(32) NOT NULL,
    PRIMARY KEY (owner_user_id, request_id)
);
"""
