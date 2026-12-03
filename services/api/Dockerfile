# Build from the repo root: docker build -f services/api/Dockerfile .
FROM golang:1.26 AS build
WORKDIR /src
COPY gen/go gen/go
COPY libs/go libs/go
COPY services/api services/api
# GOWORK=off: go.work lists every module, and only this one, gen/go and
# libs/go are copied. The replace directives in go.mod find them.
RUN cd services/api && GOWORK=off CGO_ENABLED=0 go build -trimpath -o /api .

FROM gcr.io/distroless/static-debian12:nonroot
COPY --from=build /api /api
# The skills taxonomy for pasted jobs (SKILLS_FILE), shared with ingest.
COPY radars/skills/tech.json /radars/skills/tech.json
# The Job radar dials profile subscriptions steer with (JOB_RADAR_SPEC).
COPY radars/tech.json /radars/tech.json
COPY radars/vectors/tech /radars/vectors/tech
ENV PORT=8000
EXPOSE 8000
ENTRYPOINT ["/api"]
