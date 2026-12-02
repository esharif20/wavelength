# Build from the repo root: docker build -f services/ingest/Dockerfile .
FROM golang:1.26 AS build
WORKDIR /src
COPY gen/go gen/go
COPY services/ingest services/ingest
# GOWORK=off: go.work lists every module, and only this one and gen/go are
# copied. The replace directive in go.mod finds gen/go.
RUN cd services/ingest && GOWORK=off CGO_ENABLED=0 go build -trimpath -o /ingest .

FROM gcr.io/distroless/static-debian12:nonroot
COPY --from=build /ingest /ingest
COPY radars/skills/tech.json /radars/skills/tech.json
ENV PORT=8003
EXPOSE 8003
ENTRYPOINT ["/ingest"]
