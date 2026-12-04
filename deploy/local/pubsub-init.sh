#!/bin/sh
# Creates topics and push subscriptions on the Pub/Sub emulator.
set -e
E=http://pubsub:8085/v1/projects/wavelength-local
until curl -sf "$E/topics" >/dev/null; do sleep 1; done
for t in events.raw events.embedded matches matches.dlq lab.runs tailor.requests tailor.dlq signals profile.fill profile.fill.dlq mail.events mail.events.dlq job.upserted job.upserted.dlq job.closed job.closed.dlq ingest.dlq; do
  curl -s -X PUT "$E/topics/$t" >/dev/null
done
push() { # name topic endpoint [dlq]
  body="{\"topic\":\"projects/wavelength-local/topics/$2\",\"pushConfig\":{\"pushEndpoint\":\"$3\"},\"ackDeadlineSeconds\":${ACK:-30},\"retryPolicy\":{\"minimumBackoff\":\"${MIN_RETRY:-1s}\",\"maximumBackoff\":\"${MAX_RETRY:-30s}\"}"
  [ -n "$4" ] && body="$body,\"deadLetterPolicy\":{\"deadLetterTopic\":\"projects/wavelength-local/topics/$4\",\"maxDeliveryAttempts\":5}"
  curl -s -X PUT "$E/subscriptions/$1" -H 'content-type: application/json' -d "$body}" >/dev/null
}
push embedder-push events.raw http://embedder:8001/push
push router-push events.embedded http://router:8002/push
push api-matches matches http://api:8000/push/matches matches.dlq
push api-job-vectors events.embedded http://api:8000/push/job-vectors
push api-signals signals http://api:8000/push/signals
# JR-41 inbox fill after a CV upload (reads up to 30 archive days).
ACK=300 push api-fill profile.fill http://api:8000/push/fill
# JR-70 recruiting mail (rules, then Gemini only on the live stack).
ACK=120 push api-mail mail.events http://api:8000/push/mail mail.events.dlq
ACK=600 push ingest-lab lab.runs http://ingest:8003/push/lab-run
# tailor's 300 s lease answers 503 to duplicates; back off past it.
ACK=300 MIN_RETRY=30s MAX_RETRY=600s push tailor-push tailor.requests http://tailor:8005/push/tailor tailor.dlq
for d in matches tailor; do
  curl -s -X PUT "$E/subscriptions/$d-dlq-pull" -H 'content-type: application/json' -d "{\"topic\":\"projects/wavelength-local/topics/$d.dlq\"}" >/dev/null
done
echo "pubsub topics and subscriptions ready"
