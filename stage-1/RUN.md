# Exposure — stage 1

Go service, standard library only (no third-party modules).

## Build and run with Docker

    docker build -t exposure .
    docker run -p 8080:8080 -e PORT=8080 -v exposure-data:/data exposure

If the local Docker builder lacks bridge networking, add `--network=host` to the
`docker build` (and `docker run`) command. The service listens on `$PORT`
(default `8080`) and stores its durable log in `$DATA_DIR` (default `/data`).

Health check:

    curl http://localhost:8080/health

## Run locally without Docker

    go build -o exposure .
    mkdir -p /tmp/exposure-data
    DATA_DIR=/tmp/exposure-data PORT=8080 ./exposure

`DATA_DIR` defaults to `/data` and `PORT` defaults to `8080`.

## Dev / checks

    go vet ./...
    go test ./...

## Design notes (deviations from the default stack)

None. Go + net/http, hand-written validation in the spec's fixed check order, one
mutex around state, an in-memory state replayed from an append-only JSON-lines
log fsync'd before every response, an atomic log rewrite for `/_test/reset` and
`/_test/import`, and a hand-written planner behind `planner.go`'s `computePlan`.
