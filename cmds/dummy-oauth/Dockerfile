FROM golang:1.27.4-alpine@sha256:70bd7ddea8b6cbe5d6943cde279d6b67feb10cc924fb9100d1d8757c1575b280 AS build
RUN apk add git bash make
RUN mkdir /app
WORKDIR /app
COPY go.mod .
COPY go.sum .

# Get dependencies - will also be cached if we won't change mod/sum
RUN go mod download

RUN mkdir -p cmds/dummy-oauth
COPY cmds/dummy-oauth cmds/dummy-oauth

RUN go install ./...

FROM alpine:3.25.0@sha256:69447917796609cfd4bc55d0e4989e311549510ca3c5ee4eb768e25dce5f78bc
COPY --from=build /go/bin/dummy-oauth /usr/bin
COPY build/test-certs /var/test-certs
ENTRYPOINT ["/usr/bin/dummy-oauth"]
