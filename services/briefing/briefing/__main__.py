import logging
import os

import uvicorn

from .app import create_app

logging.basicConfig(level=logging.INFO)
uvicorn.run(create_app(), host="0.0.0.0", port=int(os.environ.get("PORT", "8004")), ws_ping_interval=20)
