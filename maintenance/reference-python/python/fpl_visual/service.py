"""Explicit application assembly: business, managed media, and deterministic rendering."""

import importlib
from pathlib import Path

from fpl_visual.contracts.gateway.routing import RouteCatalog
from fpl_visual.core_access import CoreAccess as OwnerAccess
from fpl_visual.identity_clients.authorization import LiveAuthorization
from fpl_visual.internal import ComponentTransport, create_identity
from fpl_visual.runtime.http.capability_client import CapabilityClient
from fpl_visual.settings import Settings

APP_ID = "dsh-visual-workshop"
SERVICE = "visual"
PORT = 9360
PROJECT_ROOT = Path(__file__).resolve().parents[2]
CONTRACT_ROOT = Path(__file__).resolve().parent / "resources/contracts"
if not CONTRACT_ROOT.is_dir():
    CONTRACT_ROOT = PROJECT_ROOT / "contracts"


def initialize(root):
    from fpl_visual.owner_access import initialize_auth
    from fpl_visual.runtime.database.migrations import apply

    initialize_auth(root)
    from fpl_visual.core_access import initialize as initialize_identity

    initialize_identity(root)
    from fpl_visual.peer_store import MIGRATIONS as PEER_MIGRATIONS

    apply(root / "peers.db", "workshop-peer", PEER_MIGRATIONS)
    from fpl_visual.model_ledger import MIGRATIONS as CORE_MIGRATIONS

    apply(root / "core-adapter.db", "core-adapter", CORE_MIGRATIONS)
    for service, module in [
        ("visual", "workshop.storage.migrations.registry"),
        ("assets", "media.storage.migrations.registry"),
        ("rendering", "rendering.storage.migrations.registry"),
    ]:
        migrations = importlib.import_module("fpl_visual." + module).MIGRATIONS
        apply(root / service / "service.db", service, migrations)
    from fpl_visual.workshop.storage.script_block_upgrade import upgrade_script_blocks
    upgrade_script_blocks(root / "visual" / "service.db")


def create_components(root, *, run_worker=True, embedded_core=None):
    from fpl_visual.assembly.application.application import create_app as business_app
    from fpl_visual.assembly.media.application import create_app as media_app
    from fpl_visual.assembly.rendering.application import create_app as rendering_app

    if embedded_core is None:
        access = OwnerAccess(root)
    else:
        from .embedded import EmbeddedAccess
        access = EmbeddedAccess(root, embedded_core)
    catalog = RouteCatalog.read(CONTRACT_ROOT / "ownership.json")
    transport = ComponentTransport()
    transport.access = access
    from fpl_visual.core_peer import CorePeer

    transport.peer = CorePeer(root, access, transport, SERVICE)
    from fpl_visual.core_pool import CorePool

    if embedded_core is None:
        transport.core = CorePool(root, access, "visual-workshop", "视觉创作工坊")
    else:
        from .embedded import EmbeddedPool
        transport.core = EmbeddedPool(root, access, embedded_core)
    transport.components["identity"] = create_identity(access, catalog)
    credentials = access.state["credentials"]
    peers = access.state["peers"]

    def capability(service):
        return CapabilityClient(
            service=service,
            credential=credentials[service],
            catalog=catalog,
            transport=transport,
        )

    def identity(service):
        return LiveAuthorization(
            service=service, credential=credentials[service], transport=transport
        )

    def settings(service):
        import base64
        import hashlib

        encryption_key = base64.urlsafe_b64encode(
            hashlib.sha256(access.state["session_secret"].encode()).digest()
        ).decode()
        return Settings(
            fpl_database_path=str((root / service / "service.db").resolve()),
            fpl_secrets_key=encryption_key,
        )

    transport.components["assets"] = media_app(
        settings=settings("assets"),
        catalog=catalog,
        public_key=access.public_key,
        identity=identity("assets"),
        capabilities=capability("assets"),
        cleanup=run_worker,
        visual_archive_key=peers["archive"] if SERVICE == "visual" else None,
        video_archive_key=peers["archive"] if SERVICE == "video" else None,
        video_originals_key=peers["originals"],
        visual_segment_assets_key=peers["segment_assets"],
    )
    transport.components["rendering"] = rendering_app(
        settings=__import__(
            "fpl_visual.rendering.settings", fromlist=["RenderingSettings"]
        ).RenderingSettings(root / "rendering" / "service.db"),
        catalog=catalog,
        public_key=access.public_key,
        identity=identity("rendering"),
        capabilities=capability("rendering"),
        run_worker=run_worker,
        video_media_key=peers["media"],
        video_originals_key=peers["originals"],
    )
    options = dict(
        state_root=root / SERVICE,
        catalog=catalog,
        public_key=access.public_key,
        credential=credentials[SERVICE],
        transport=transport,
        run_worker=run_worker,
        archive_key=peers["archive"],
    )
    if SERVICE == "visual":
        options.update(
            generation_key=peers["generation"],
            video_segment_key=peers["segment"],
            segment_assets_key=peers["segment_assets"],
        )
    else:
        options.update(
            media_key=peers["media"],
            segment_visual_key=peers["segment"],
            schema_path=CONTRACT_ROOT / "source-openapi.json",
        )
    transport.components[SERVICE] = business_app(**options)
    from fpl_visual.account_models import create_models

    transport.components["models"] = create_models(
        root, access, transport.core, transport, run_worker=run_worker
    )
    from fpl_visual.core_segment_transfer import install as install_segments

    install_segments(transport, access, SERVICE)
    return access, catalog, transport
