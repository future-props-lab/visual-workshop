"""Durable receipts for resource-scoped, revision-checked editing batches."""

from datetime import datetime

from sqlalchemy import DateTime, ForeignKey, String
from sqlalchemy.orm import Mapped, mapped_column

from fpl_core.operation_receipts import receipt_json_type

from fpl_visual.runtime.database.orm_base import Base, external_id
from fpl_visual.runtime.time import utc_now


class ProjectOperationReceipt(Base):
    __tablename__ = "project_operation_receipts"

    owner_user_id: Mapped[str] = mapped_column(
        String(36), ForeignKey(external_id("users"), ondelete="CASCADE"), primary_key=True
    )
    resource_kind: Mapped[str] = mapped_column(String(40), primary_key=True)
    resource_id: Mapped[str] = mapped_column(String(64), primary_key=True)
    request_id: Mapped[str] = mapped_column(String(64), primary_key=True)
    fingerprint: Mapped[str] = mapped_column(String(64))
    result: Mapped[dict] = mapped_column(receipt_json_type())
    created_at: Mapped[datetime] = mapped_column(DateTime, default=utc_now)
