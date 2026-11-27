"""Project attachment migration through the real authenticated product boundary."""

from fastapi.testclient import TestClient
from fpl_visual.embedded import prepare
from fpl_visual.gateway import create_app


def test_archive_existing_file_preserves_bytes_and_is_idempotent(tmp_path):
    host = prepare(tmp_path / "visual", 19360)
    app = create_app(
        tmp_path / "visual",
        port=19360,
        run_worker=False,
        embedded_core=host,
        launch_secret="project-files-test-secret",
    )
    with TestClient(
        app, base_url="http://127.0.0.1:19360", headers={"Origin": "http://127.0.0.1:19360"}
    ) as client:
        assert client.get("/v1/app/file-projects").status_code == 401
        assert (
            client.post(
                "/__desktop/session", headers={"x-fpl-launch": "project-files-test-secret"}
            ).status_code
            == 200
        )
        csrf = client.cookies.get("dsh_visual_workshop_csrf")
        client.headers["X-CSRF-Token"] = csrf
        response = client.post(
            "/v1/visual-workshop/projects", json={"title": "Archived project", "kind": "canvas"}
        )
        assert response.status_code == 200, response.text
        project = response.json()["id"]
        assert any(p["id"] == project for p in client.get("/v1/app/file-projects").json()["items"])
        response = client.post(
            "/v1/core/rpc",
            json={
                "method": "resource.put",
                "params": {
                    "name": "hello.txt",
                    "mime_type": "text/plain",
                    "data_base64": "aGVsbG8=",
                },
            },
        )
        assert response.status_code == 200, response.text
        resource = response.json()
        if "result" in resource:
            resource = resource["result"]
        body = {"project_id": project, "source": "core", "source_id": resource["id"]}
        for _ in range(2):
            response = client.post("/v1/app/project-files", json=body)
            assert response.status_code == 200, response.text
        items = client.get("/v1/app/project-files", params={"project_id": project}).json()["items"]
        assert len(items) == 1
        assert client.get(items[0]["content_url"]).content == b"hello"
        assert (
            client.get(
                "/v1/app/project-files",
                params={"project_id": "00000000-0000-0000-0000-000000000000"},
            ).status_code
            == 404
        )
        assert (
            client.post("/v1/app/project-files", json={**body, "source": "invalid"}).status_code
            == 422
        )
        assert (
            client.post(
                "/v1/app/project-files", json={**body, "project_id": "not-a-project"}
            ).status_code
            == 422
        )

        source = items[0]["content_url"]
        response = client.request("DELETE", "/v1/app/project-files", json=body)
        assert response.status_code == 200, response.text
        assert client.get(source).status_code == 404
        original = "/v1/core/file-library/entries/" + resource["id"] + "/content"
        assert client.get(original).content == b"hello"
        assert (
            client.get("/v1/app/project-files", params={"project_id": project}).json()["items"]
            == []
        )
        assert client.post("/v1/app/project-files", json=body).status_code == 200
        assert (
            client.get("/v1/app/legacy-file-receipts").json()["items"][0]["source_id"]
            == resource["id"]
        )

        import io

        from PIL import Image

        folder = client.post("/v1/file-folders", json={"scope": "library", "name": "nested"})
        assert folder.status_code == 200, folder.text
        image = io.BytesIO()
        Image.new("RGB", (8, 8), "blue").save(image, format="PNG")
        uploaded = client.post(
            "/v1/files",
            data={"folder_id": folder.json()["id"]},
            files={"upload": ("same-name.png", image.getvalue(), "image/png")},
        )
        assert uploaded.status_code == 200, uploaded.text
        asset = uploaded.json()
        assert any(
            x["id"] == asset["id"]
            for x in client.get("/v1/app/legacy-application-files").json()["items"]
        )
        application_body = {
            "project_id": project,
            "source": "application",
            "source_id": asset["id"],
        }
        for _ in range(2):
            archived = client.post("/v1/app/project-files", json=application_body)
            assert archived.status_code == 200, archived.text
            assert archived.json()["sha256"]
        assert client.get(archived.json()["content_url"]).content == image.getvalue()
        assert (
            len(client.get("/v1/app/project-files", params={"project_id": project}).json()["items"])
            == 2
        )

        removed_source = client.delete(
            "/v1/files/" + asset["id"], params={"expected_revision": asset["revision"]}
        )
        assert removed_source.status_code == 200, removed_source.text
        assert client.get(archived.json()["content_url"]).content == image.getvalue()
        assert client.post("/v1/app/project-files", json=application_body).status_code == 200

        # A hidden archival copy can be linked to another readable project
        # without changing its bytes or depending on the deleted legacy source.
        another = client.post(
            "/v1/visual-workshop/projects", json={"title": "Second attachment project", "kind": "canvas"}
        ).json()["id"]
        copied_body = {"project_id": another, "source": "core", "source_id": archived.json()["resource_id"]}
        reused = client.post("/v1/app/project-files", json=copied_body)
        assert reused.status_code == 200, reused.text
        assert client.get(reused.json()["content_url"]).content == image.getvalue()
        assert client.post("/v1/app/project-files", json=copied_body).status_code == 200

        user = host.accounts.create("second", "Second", "isolated-second-password")
        audience = host.options.identity_id or host.options.application_id
        host.accounts.grant(user["id"], audience)
        token, _ = host.accounts.issue(user["id"], audience=audience)
        client.cookies.clear()
        client.cookies.set("dsh_visual_workshop_session", token)
        assert (
            client.get("/v1/app/project-files", params={"project_id": project}).status_code == 404
        )
        assert client.get("/v1/app/legacy-file-receipts").json()["items"] == []
