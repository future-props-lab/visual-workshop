"""Export an existing application's plugin connection without reinitializing state."""
import hashlib
import hmac
import json
import sys
from fpl_visual.cli import main


def test_connect_agent_exports_private_receipt(application, tmp_path, monkeypatch, capsys):
    app, _, root = application
    output = tmp_path / 'connection' / 'plugin.json'
    owner_before = (root / 'owner.json').read_bytes()
    monkeypatch.setattr(sys, 'argv', ['fpl-visual', 'connect-agent', '--state-root', str(root), '--port', '19660', '--output', str(output)])
    main()
    value = json.loads(output.read_text())
    expected = hmac.new(app.state.owner_access.state['session_secret'].encode(), b'dsh-plugin-v1', hashlib.sha256).hexdigest()
    assert value == {'endpoint': 'http://127.0.0.1:19660', 'token': expected}
    assert output.stat().st_mode & 0o077 == 0
    assert (root / 'owner.json').read_bytes() == owner_before
    assert expected not in capsys.readouterr().out
