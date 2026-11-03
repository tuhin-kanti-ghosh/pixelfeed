FROM golang:1.27-alpine AS build

WORKDIR /src

COPY go.mod go.sum ./
RUN go mod download

COPY . .
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/pixelfeed ./cmd/pixelfeed

FROM alpine:3.22

RUN apk add --no-cache ca-certificates tzdata \
    && addgroup -S -g 1000 app \
    && adduser -S -D -H -u 1000 -G app app \
    && mkdir -p /app/data/media \
    && chown -R 1000:1000 /app

WORKDIR /app
COPY --from=build --chown=1000:1000 /out/pixelfeed /app/pixelfeed

USER 1000:1000
EXPOSE 8080

ENTRYPOINT ["/app/pixelfeed"]
CMD ["serve"]
