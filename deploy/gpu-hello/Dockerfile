# GH-3: smallest possible Cloud Run GPU service, to confirm L4 quota and
# measure cold start before the briefing image exists.
FROM python:3.12-slim
COPY server.py /server.py
ENV PORT=8080 PYTHONUNBUFFERED=1
CMD ["python", "/server.py"]
