from types import SimpleNamespace

from fpl_visual.contracts.model_service.generation_tasks import VideoGenerationTaskCreateIn
from fpl_visual.workshop.outputs.input_revision import freeze_input, legacy_input


def test_video_request_with_unsupported_switches_can_freeze_without_changing_request():
    request = VideoGenerationTaskCreateIn(
        kind="video", model_id="motion", prompt="replace actor", mode="reference",
        ratio="16:9", resolution="768p",
        reference_asset_ids=["actor"], video_asset_ids=["source"],
    )
    before = request.model_dump()
    frozen = freeze_input(
        dict(id="shot", kind="video", generation_draft=dict(prompt="replace actor")),
        [], arguments=request,
    )
    assert frozen["draft"]["watermark"] is True
    assert frozen["draft"]["generate_audio"] is False
    assert frozen["references"]["video_asset_ids"] == ["source"]
    assert request.model_dump() == before
    assert request.watermark is None and request.generate_audio is None


def test_legacy_video_with_null_switches_still_has_readable_history():
    task = SimpleNamespace(
        id="task", canvas_node_id="shot", generation_kind="video", input_revision=None,
        request_payload=dict(prompt="old request", watermark=None, generate_audio=None,
                             reference_asset_ids=["actor"], video_asset_ids=["source"]),
    )
    frozen = legacy_input(task)
    assert frozen["status"] == "partial"
    assert frozen["draft"]["generate_audio"] is False
    assert frozen["references"]["video_asset_ids"] == ["source"]
    assert task.request_payload["watermark"] is None
