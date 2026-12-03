FROM golang:1.25.3 AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN go build -trimpath -o /out/rideforge ./cmd/api

FROM build AS test-race
RUN go test -race ./...

FROM debian:bookworm-slim
RUN apt-get update && apt-get install -y --no-install-recommends ca-certificates curl && rm -rf /var/lib/apt/lists/*
COPY --from=build /out/rideforge /usr/local/bin/rideforge
USER 10001:10001
ENTRYPOINT ["/usr/local/bin/rideforge"]
