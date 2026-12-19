# syntax=docker/dockerfile:1

FROM golang:1.27-alpine AS build
WORKDIR /src
COPY go.mod ./
COPY *.go ./
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/exposure .

FROM alpine:3.20
RUN mkdir -p /data
COPY --from=build /out/exposure /usr/local/bin/exposure
EXPOSE 8080
ENTRYPOINT ["exposure"]
