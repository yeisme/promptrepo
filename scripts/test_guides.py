#!/usr/bin/env python3
"""Run the existing Go guide tests with redacted per-run evidence."""
from datetime import datetime, timezone
import json
import os
from pathlib import Path
import subprocess
import uuid

root = Path(__file__).resolve().parents[1]
run = root / 'temp/integration-test-runs' / (datetime.now(timezone.utc).strftime('%Y%m%dT%H%M%SZ') + '-guides-' + uuid.uuid4().hex[:8])
(run / 'artifacts').mkdir(parents=True)
command = ['go', 'test', './...', '-run', 'TestGuide|TestLegacyFullGuide', '-count=1']
(run / 'command.txt').write_text("CGO_ENABLED=0 go test ./... -run 'TestGuide|TestLegacyFullGuide' -count=1\n")
(run / 'env.json').write_text(json.dumps({'CGO_ENABLED': '0', 'provider_calls': 0, 'external_network': False}))
result = subprocess.run(command, cwd=root, env={**os.environ, 'CGO_ENABLED': '0'}, capture_output=True, text=True)
for name, body in [('stdout.log', result.stdout), ('stderr.log', result.stderr)]:
    (run / name).write_text(body.replace(str(root), '<project>').replace(str(Path.home()), '<home>'))
code = result.returncode if result.returncode >= 0 else 128 - result.returncode
(run / 'summary.json').write_text(json.dumps({'status': 'passed' if code == 0 else 'failed', 'exit_code': code, 'provider_calls': 0}, indent=2) + '\n')
print('integration_evidence=' + str(run.relative_to(root)))
raise SystemExit(code)
