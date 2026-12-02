"""Drive a running briefing service: start unsteered, then push weights mid-stream.

    uv run python try_ws.py --url ws://localhost:8004/ws?dev_user=me --at 60 --weights practical=0.6
"""

from __future__ import annotations

import argparse
import asyncio
import json

import websockets


async def main(url: str, at: int, weights: dict, max_tokens: int) -> None:
    async with websockets.connect(url) as ws:
        await ws.send(json.dumps({"type": "start", "sub_id": "demo", "weights": {}, "max_tokens": max_tokens}))
        sent = False
        async for raw in ws:
            f = json.loads(raw)
            if f["type"] == "token":
                print(f["text"], end="", flush=True)
                if not sent and f["i"] >= at:
                    await ws.send(json.dumps({"type": "weights", "weights": weights}))
                    sent = True
            elif f["type"] == "weights_applied":
                print(f"\n[[weights {weights} applied at token {f['at_token']}]]\n", end="", flush=True)
            else:
                print(f"\n{f}")
                if f["type"] == "error":
                    return


if __name__ == "__main__":
    p = argparse.ArgumentParser()
    p.add_argument("--url", default="ws://localhost:8004/ws?dev_user=me")
    p.add_argument("--at", type=int, default=60)
    p.add_argument("--max-tokens", type=int, default=200)
    p.add_argument("--weights", nargs="*", default=["practical=0.6"])
    a = p.parse_args()
    w = {k: float(v) for k, v in (x.split("=") for x in a.weights)}
    asyncio.run(main(a.url, a.at, w, a.max_tokens))
