#!/usr/bin/env python3
"""Generate only; NEVER execute Go. Pass printed overlay to the isolated Go runner.

  python3 sessionruntime/testdata/discovery-grant-v1/overlay.py /absolute/private/output
  <isolated-go-wrapper> test -overlay=/absolute/private/output/overlay.json \
      -tags=discovery_grant_overlay -run '^TestDiscoveryGrantOverlay' ./sessionruntime

bridge.go.txt is deliberately not a Go source file in ordinary/tagged builds.
The synthetic destination must remain absent. No workflow is activated here.
"""
import hashlib
import json
import os
from pathlib import Path
import sys

here = Path(__file__).resolve().parent
root = here.parents[2]
out = Path(sys.argv[1]).resolve()
out.mkdir(mode=0o700, parents=True, exist_ok=True)
os.chmod(out, 0o700)
destination = root / 'internal/managedprocess/discovery_grant_overlay_bridge.go'
if destination.exists():
    raise SystemExit('refuse existing bridge destination')
source = here / 'bridge.go.txt'
bridge = out / 'bridge.go'
bridge.write_bytes(source.read_bytes())
os.chmod(bridge, 0o600)
overlay = out / 'overlay.json'
overlay.write_text(json.dumps({'Replace': {str(destination): str(bridge)}}, indent=2) + '\n')
(out / 'bridge.sha256').write_text(hashlib.sha256(bridge.read_bytes()).hexdigest() + '\n')
print(overlay)
