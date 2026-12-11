"""Visual-owned route extensions, without changing the imported Identity contract."""

from fpl_visual.contracts.gateway.routing import operation_pattern
from fpl_visual.contracts.identity.route_permissions import route_permission as shared_permission

_OUTPUT = "/v1/visual-workshop/projects/{project_id}/nodes/{node_id}/outputs/{output_id}"
_CARDS = "/v1/visual-workshop/asset-cards"
_EXTENSIONS = (
    ("POST", operation_pattern(_CARDS + "/archive"), "content.write"),
    ("POST", operation_pattern(_CARDS + "/deletion-impact"), "content.write"),
    ("POST", operation_pattern(_CARDS + "/deletions"), "content.write"),
    ("GET", operation_pattern(_CARDS + "/cleanups"), "content.read"),
    ("GET", operation_pattern(_CARDS + "/cleanups/{request_id}"), "content.read"),
    ("POST", operation_pattern(_CARDS + "/cleanups/{request_id}/retry"), "content.write"),
    ("GET", operation_pattern(_OUTPUT + "/input-candidates"), "content.read"),
    ("PUT", operation_pattern(_OUTPUT + "/input-binding"), "content.write"),
)


def route_permission(method, path):
    return next((permission for verb, pattern, permission in _EXTENSIONS
                 if verb == method.upper() and pattern.fullmatch(path)), None) or shared_permission(method, path)
