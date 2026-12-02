GO_MODS := $(wildcard gen/go services/router services/matcher services/api services/ingest)
PY_PROJS := $(wildcard services/embedder services/briefing lab)

.PHONY: up down proto test test-go test-py test-web briefing web

up: ## start the local stack (emulators + services)
	docker compose up -d --build

down:
	docker compose down

proto: ## regenerate Go code from proto/
	protoc -I proto --go_out=gen/go --go_opt=paths=source_relative \
	  --go-grpc_out=gen/go --go-grpc_opt=paths=source_relative proto/wavelength/v1/match.proto

test: test-go test-py test-web

test-go:
	@for m in $(GO_MODS); do if ls $$m/*.go $$m/*/*.go >/dev/null 2>&1; then echo "== go test $$m"; (cd $$m && go test ./...) || exit 1; fi; done

test-py:
	@for p in $(PY_PROJS); do if [ -f $$p/pyproject.toml ]; then echo "== pytest $$p"; (cd $$p && uv run --frozen pytest -q -m "not slow" || [ $$? = 5 ]) || exit 1; fi; done

test-web:
	@if [ -f web/package.json ]; then cd web && ([ -d node_modules ] || npm ci --silent) && npm test --silent -- --run; fi

briefing: ## run the briefing service natively on MPS
	cd services/briefing && uv run python -m briefing

web:
	cd web && npm run dev
