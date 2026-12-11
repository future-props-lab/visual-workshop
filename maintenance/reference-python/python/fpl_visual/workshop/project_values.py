"""Project response values shared by the installed and compatibility sites."""

from fpl_visual.workshop.schemas.workshop import VisualWorkshopProjectOut
from fpl_visual.workshop.storage.models import VisualWorkshopProject
from fpl_visual.runtime.time import iso_utc


def project_out(row: VisualWorkshopProject) -> VisualWorkshopProjectOut:
    return VisualWorkshopProjectOut(
        id=row.id,
        title=row.title,
        is_official=row.is_official,
        kind=row.kind,
        status=row.status,
        revision=row.revision,
        created_at=iso_utc(row.created_at),
        updated_at=iso_utc(row.updated_at),
    )
