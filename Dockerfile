FROM --platform=$BUILDPLATFORM golang:1.26.12-alpine AS build

WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download

COPY *.go ./
COPY internal/ ./internal/
COPY web/ ./web/
ARG TARGETOS
ARG TARGETARCH
RUN CGO_ENABLED=0 GOOS="$TARGETOS" GOARCH="$TARGETARCH" \
    go build -trimpath -ldflags="-s -w" -o /out/mybackup .

FROM alpine:3.23

RUN apk add --no-cache ffmpeg heif-thumbnailer nodejs npm \
    && addgroup -S -g 10001 mybackup \
    && adduser -S -D -H -u 10001 -G mybackup mybackup \
    && install -d -m 0700 -o mybackup -g mybackup /data

COPY --from=build /out/mybackup /usr/local/bin/mybackup

ENV MYBACKUP_DATA=/data \
    TMPDIR=/data \
    MYBACKUP_HTTP_ADDR=0.0.0.0:8080 \
    MYBACKUP_SFTP_ADDR=0.0.0.0:2022
EXPOSE 8080 2022
USER mybackup:mybackup
ENTRYPOINT ["/usr/local/bin/mybackup"]
