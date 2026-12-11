from sqlalchemy.ext.asyncio import AsyncSession

from fpl_visual.media.storage.file_paths import AssetStorage
from fpl_visual.media.storage.models import VisualAsset, VisualAssetFolder
from fpl_visual.media.storage.uploads import AssetLibrary
from fpl_visual.settings import Settings
from fpl_visual.contracts.asset_library.errors import AssetError


class VisualAssetContext:
    def __init__(
        self, session: AsyncSession, settings: Settings, owner_user_id: str, *, project_exists=None
    ) -> None:
        self.session = session
        self.settings = settings
        self.owner_user_id = owner_user_id
        self.storage = AssetStorage(settings)
        self.library = AssetLibrary(session, settings)
        self.project_exists = project_exists

    async def _project(self, project_id: str) -> None:
        if self.project_exists is not None:
            if not await self.project_exists(project_id):
                raise AssetError("项目不存在", code="not_found", status=404)
            return
        raise ValueError("项目存在性端口未装配")

    async def _folder(self, folder_id: str) -> VisualAssetFolder:
        row = await self.session.get(VisualAssetFolder, folder_id)
        if row is None:
            raise AssetError("文件夹不存在", code="not_found", status=404)
        return row

    async def _asset(self, asset_id: str) -> VisualAsset:
        row = await self.session.get(VisualAsset, asset_id)
        if row is None:
            raise AssetError("文件不存在", code="not_found", status=404)
        return row

    async def _validate_folder_scope(
        self, folder_id: str | None, project_id: str | None
    ) -> VisualAssetFolder | None:
        if folder_id is None:
            return None
        folder = await self._folder(folder_id)
        if folder.project_id != project_id:
            raise AssetError("文件夹不属于当前文件域", code="scope_mismatch")
        return folder
