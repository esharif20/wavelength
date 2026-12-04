GO_MODS := $(wildcard gen/go libs/go services/router services/matcher services/api services/ingest)
PY_PROJS := $(wildcard services/embedder services/briefing lab)

.PHONY: up down proto test test-go test-py test-web test-rules e2e briefing web deploy smoke live-e2e

up: ## start the local stack (emulators + services) and seed the company list
	docker compose up -d --build
	@until curl -sf localhost:8080 >/dev/null; do sleep 1; done
	cd services/ingest && FIRESTORE_EMULATOR_HOST=localhost:8080 GOOGLE_CLOUD_PROJECT=wavelength-local \
	  go run ./seed -slugs ../../seed/tech-companies.json

down:
	docker compose down

proto: ## regenerate Go code from proto/
	protoc -I proto --go_out=gen/go --go_opt=paths=source_relative \
	  --go-grpc_out=gen/go --go-grpc_opt=paths=source_relative proto/wavelength/v1/match.proto

test: test-go test-py test-web test-deploy

test-go:
	@for m in $(GO_MODS); do if ls $$m/*.go $$m/*/*.go >/dev/null 2>&1; then echo "== go test $$m"; (cd $$m && go test ./...) || exit 1; fi; done

test-py:
	@for p in $(PY_PROJS); do if [ -f $$p/pyproject.toml ]; then echo "== pytest $$p"; (cd $$p && uv run --frozen pytest -q -m "not slow" || [ $$? = 5 ]) || exit 1; fi; done

test-web:
	@if [ -f web/package.json ]; then cd web && ([ node_modules/.package-lock.json -nt package-lock.json ] || npm ci --silent) && npm test --silent -- --run; fi

briefing: ## run the briefing service natively on MPS
	cd services/briefing && uv run python -m briefing

web:
	cd web && npm run dev

test-deploy: ## deploy script checks with a stub gcloud
	bash deploy/test/pubsub-paused.sh
	bash deploy/test/smoke-private.sh
	bash deploy/test/changes-twins.sh

test-rules: ## firestore.rules against the emulator (needs JDK 21+ and firebase-tools)
	cd deploy/rules-test && ([ -d node_modules ] || npm ci --silent) && npm test

e2e: ## local end-to-end smoke on the compose stack (GH-25)
	bash deploy/local/e2e.sh

deploy: ## full GCP deploy; needs PROJECT_ID and VITE_FIREBASE_API_KEY (see deploy/bootstrap.sh)
	bash deploy/deploy.sh

smoke: ## check the deployed services; SMOKE=--full for the whole system
	bash deploy/smoke.sh $(SMOKE)

live-e2e: ## one live Event end to end on GCP (wakes the GPU: ~$0.26)
	uv run -q --no-project --with websockets python deploy/live-e2e.py
