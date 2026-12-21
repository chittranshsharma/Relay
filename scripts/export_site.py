"""Export only the browser beta from a running local relay site."""

import os
from http.client import HTTPConnection
from pathlib import Path

out = Path("dist/relay")
out.mkdir(parents=True, exist_ok=False)
(out / "site").mkdir()
assets = [
    "agency-ui.mjs",
    "agency.mjs",
    "audit-core.mjs",
    "audit.css",
    "audit.mjs",
    "backup.mjs",
    "compare.mjs",
    "courier.png",
    "fraunces-LICENSE.txt",
    "fraunces.woff2",
    "manrope-LICENSE.txt",
    "manrope.woff2",
    "style.css",
    "workspace-ui.mjs",
    "workspace.css",
    "workspace.mjs",
]
routes = {"index.html": "/", "audit.html": "/audit"}
routes.update({"site/" + name: "/site/" + name for name in assets})
for path, route in routes.items():
    conn = HTTPConnection(
        "127.0.0.1", int(os.getenv("RELAY_HTTP_PORT", "8080")), timeout=10
    )
    conn.request("GET", route)
    response = conn.getresponse()
    if response.status != 200:
        raise RuntimeError(f"{route} returned {response.status}")
    data = response.read()
    conn.close()
    if path == "index.html" and b"/dashboard" in data:
        raise RuntimeError("Start the standalone site instead of the intake API")
    (out / path).write_bytes(data)
(out / "vercel.json").write_bytes(Path("deploy/vercel.json").read_bytes())
