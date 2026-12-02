"""Durable card deletion receipts and file reservations."""

from sqlalchemy import JSON, Integer, String
from sqlalchemy.orm import Mapped, mapped_column

from fpl_visual.runtime.database.orm_base import Base


class VisualCardCleanup(Base):
    __tablename__ = "visual_card_cleanups"
    owner_user_id: Mapped[str] = mapped_column(String(36), primary_key=True)
    request_id: Mapped[str] = mapped_column(String(36), primary_key=True)
    fingerprint: Mapped[str] = mapped_column(String(64))
    deleted_card_ids: Mapped[list] = mapped_column(JSON)
    changed_cards: Mapped[list] = mapped_column(JSON)
    detached_documents: Mapped[list] = mapped_column(JSON, default=list)
    reference_request_ids: Mapped[list] = mapped_column(JSON, default=list)


class VisualCardCleanupFile(Base):
    __tablename__ = "visual_card_cleanup_files"
    owner_user_id: Mapped[str] = mapped_column(String(36), primary_key=True)
    request_id: Mapped[str] = mapped_column(String(36), primary_key=True)
    asset_id: Mapped[str] = mapped_column(String(36), primary_key=True)
    revision: Mapped[int] = mapped_column(Integer)
    status: Mapped[str] = mapped_column(String(16))
    data: Mapped[dict] = mapped_column(JSON)
