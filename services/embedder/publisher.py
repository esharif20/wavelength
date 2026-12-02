"""Publishes embedded Events to events.embedded. The Protocol lets tests inject a fake."""
import json
import os
from typing import Protocol


class Publisher(Protocol):
    def publish(self, event: dict) -> None: ...


class PubSubPublisher:
    def __init__(self) -> None:
        from google.cloud import pubsub_v1
        project = os.environ.get("GOOGLE_CLOUD_PROJECT", "wavelength-local")
        self._c = pubsub_v1.PublisherClient()  # honours PUBSUB_EMULATOR_HOST
        self._topic = self._c.topic_path(project, os.environ.get("EMBEDDED_TOPIC", "events.embedded"))

    def publish(self, event: dict) -> None:
        # Blocks for the server ack so a failure surfaces as a 5xx and Pub/Sub retries.
        self._c.publish(self._topic, json.dumps(event).encode(), event_id=event["event_id"]).result(timeout=10)
