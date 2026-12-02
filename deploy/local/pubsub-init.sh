#!/bin/sh
# Creates topics and push subscriptions on the Pub/Sub emulator.
set -e
E=http://pubsub:8085/v1/projects/wavelength-local
until curl -sf "$E/topics" >/dev/null; do sleep 1; done
for t in events.raw events.embedded matches matches.dlq lab.runs; do
  curl -s -X PUT "$E/topics/$t" >/dev/null
done
push() { # name topic endpoint [dlq]
  body="{\"topic\":\"projects/wavelength-local/topics/$2\",\"pushConfig\":{\"pushEndpoint\":\"$3\"},\"ackDeadlineSeconds\":${ACK:-30},\"retryPolicy\":{\"minimumBackoff\":\"1s\",\"maximumBackoff\":\"30s\"}"
  [ -n "$4" ] && body="$body,\"deadLetterPolicy\":{\"deadLetterTopic\":\"projects/wavelength-local/topics/$4\",\"maxDeliveryAttempts\":5}"
  curl -s -X PUT "$E/subscriptions/$1" -H 'content-type: application/json' -d "$body}" >/dev/null
}
push embedder-push events.raw http://embedder:8001/push
push router-push events.embedded http://router:8002/push
push api-matches matches http://api:8000/push/matches matches.dlq
ACK=600 push ingest-lab lab.runs http://ingest:8003/push/lab-run
curl -s -X PUT "$E/subscriptions/matches-dlq-pull" -H 'content-type: application/json' -d '{"topic":"projects/wavelength-local/topics/matches.dlq"}' >/dev/null
echo "pubsub topics and subscriptions ready"
