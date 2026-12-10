# syntax=docker/dockerfile:1.7
FROM golang:1.23-alpine AS builder
WORKDIR /src

COPY . .
RUN go mod tidy && CGO_ENABLED=0 GOOS=linux go build -trimpath -ldflags="-s -w" -o /out/strm-forge ./cmd/strm-forge

FROM gcr.io/distroless/static-debian12:nonroot
COPY --from=builder /out/strm-forge /usr/local/bin/strm-forge
USER 65532:65532
EXPOSE 80 443 8080
ENTRYPOINT ["/usr/local/bin/strm-forge"]
