FROM golang:1.22-alpine AS builder
WORKDIR /src
COPY go.mod .
COPY *.go .
RUN go build -o /hikbackup .

FROM alpine:3.19
RUN apk add --no-cache tzdata ca-certificates
COPY --from=builder /hikbackup /usr/local/bin/hikbackup
ENTRYPOINT ["hikbackup"]
CMD ["-config", "/config/config.json"]
