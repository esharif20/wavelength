# Build from the repo root: docker build -f services/router/Dockerfile .
FROM golang:1.26 AS build
WORKDIR /src
COPY gen/go gen/go
COPY services/router services/router
# GOWORK=off: go.work lists every module, and only this one and gen/go are
# copied. The replace directive in go.mod finds gen/go.
RUN cd services/router && GOWORK=off CGO_ENABLED=0 go build -trimpath -o /router .

FROM gcr.io/distroless/static-debian12:nonroot
COPY --from=build /router /router
ENV PORT=8002
EXPOSE 8002
ENTRYPOINT ["/router"]
