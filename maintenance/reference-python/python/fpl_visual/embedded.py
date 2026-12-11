"""Visual-owned binding to the public embedded Core adapters."""

from fpl_core.adapters import EmbeddedIdentityMixin, EmbeddedPool as PublicPool, prepare_product
from .core_access import CoreAccess
from .core_port import CoreUnavailable
from .owner_access import OwnerAccess


class EmbeddedAccess(EmbeddedIdentityMixin, CoreAccess):
    pass


class EmbeddedPool(PublicPool):
    def __init__(self, root, access, host):
        super().__init__(root, access, host, error_type=CoreUnavailable)


def prepare(root, port):
    from .service import APP_ID, initialize

    return prepare_product(root, port, application_id='visual-workshop', identity_id=APP_ID,
        title='视觉创作工坊', initialize=initialize, owner_id=lambda path: OwnerAccess(path).owner_id)
