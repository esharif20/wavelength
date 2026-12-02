#!/bin/sh
# usage: src/build.sh d01 01-high-level   (run from anywhere)
# Writes docs/architecture/<name>.{excalidraw,png,svg}. Needs python3 and a
# Python with playwright + system Chrome (the excalidraw-diagram skill venv works).
set -e
cd "$(dirname "$0")"
PY="${RENDER_PY:-$HOME/.claude/skills/excalidraw-diagram/references/.venv/bin/python}"
python3 "$1.py" "../$2.excalidraw"
"$PY" render.py "../$2.excalidraw"
