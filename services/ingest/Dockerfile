# Built from the repo root: docker build -f services/ingest/Dockerfile .
FROM golang:1.26 AS build
WORKDIR /src
COPY go.work ./
COPY gen/ gen/
COPY services/ services/
RUN CGO_ENABLED=0 go build -o /ingest ./services/ingest

FROM gcr.io/distroless/static-debian12
COPY --from=build /ingest /ingest
ENV PORT=8003
ENTRYPOINT ["/ingest"]
