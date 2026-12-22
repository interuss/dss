FROM golang:1.27.5-alpine@sha256:8a75a689dd0c842764e6df05ff6d8a06fd2c2824f3668352f747bef28e6b39fa

WORKDIR /go/src/app

ADD . .
RUN go mod init
RUN go build  -o gen-cert

CMD ["./gen-cert"]
