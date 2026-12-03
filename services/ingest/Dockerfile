# Build from the repo root: docker build -f services/ingest/Dockerfile .
FROM golang:1.26 AS build
WORKDIR /src
COPY gen/go gen/go
COPY libs/go libs/go
COPY services/ingest services/ingest
# GOWORK=off: go.work lists every module, and only this one, gen/go and
# libs/go are copied. The replace directives in go.mod find them.
RUN cd services/ingest && GOWORK=off CGO_ENABLED=0 go build -trimpath -o /ingest .

FROM gcr.io/distroless/static-debian12:nonroot
COPY --from=build /ingest /ingest
COPY radars/skills/tech.json /radars/skills/tech.json
ENV PORT=8003
EXPOSE 8003
ENTRYPOINT ["/ingest"]
