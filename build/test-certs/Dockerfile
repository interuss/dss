FROM golang:1.27.4-alpine@sha256:70bd7ddea8b6cbe5d6943cde279d6b67feb10cc924fb9100d1d8757c1575b280

WORKDIR /go/src/app

ADD . .
RUN go mod init
RUN go build  -o gen-cert

CMD ["./gen-cert"]
