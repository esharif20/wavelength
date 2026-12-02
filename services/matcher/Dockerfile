# Build from the repo root: docker build -f services/matcher/Dockerfile .
# Compile on the build machine for the target arch instead of emulating it.
FROM --platform=$BUILDPLATFORM golang:1.26 AS build
ARG TARGETOS TARGETARCH
WORKDIR /src
COPY gen/go gen/go
COPY services/matcher services/matcher
# GOWORK=off: go.work lists every module, and only this one and gen/go are
# copied. The replace directive in go.mod finds gen/go.
RUN cd services/matcher && GOWORK=off CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH go build -trimpath -o /matcher .

FROM gcr.io/distroless/static-debian12:nonroot
COPY --from=build /matcher /matcher
ENV PORT=9000
EXPOSE 9000
ENTRYPOINT ["/matcher"]
