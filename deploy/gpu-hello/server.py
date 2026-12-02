"""GET / reports the GPU Cloud Run attached and how long this instance has run."""
import json
import os
import shutil
import subprocess
import time
from http.server import BaseHTTPRequestHandler, HTTPServer

STARTED = time.time()


def gpu() -> str:
    # Cloud Run mounts the NVIDIA driver and tools under /usr/local/nvidia.
    exe = shutil.which("nvidia-smi") or "/usr/local/nvidia/bin/nvidia-smi"
    try:
        out = subprocess.run(
            [exe, "--query-gpu=name,memory.total,driver_version", "--format=csv,noheader"],
            capture_output=True, text=True, timeout=10,
        )
        return (out.stdout or out.stderr).strip()
    except (OSError, subprocess.TimeoutExpired) as e:
        return f"nvidia-smi failed: {e}"


class Handler(BaseHTTPRequestHandler):
    def do_GET(self):
        body = {"ok": True} if self.path in ("/health", "/healthz") else {
            "gpu": gpu(),
            "instance_uptime_s": round(time.time() - STARTED, 3),
            "revision": os.environ.get("K_REVISION", ""),
        }
        data = json.dumps(body).encode()
        self.send_response(200)
        self.send_header("Content-Type", "application/json")
        self.send_header("Content-Length", str(len(data)))
        self.end_headers()
        self.wfile.write(data)


HTTPServer(("", int(os.environ.get("PORT", "8080"))), Handler).serve_forever()
