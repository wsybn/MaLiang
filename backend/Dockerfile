FROM golang:1.26.11-bookworm AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY cmd/ cmd/
COPY internal/ internal/
RUN CGO_ENABLED=0 go build -trimpath -o /out/ ./cmd/server ./cmd/run-evals ./cmd/image-evals ./cmd/asset-benchmark

FROM debian:bookworm-slim
RUN apt-get update && apt-get install -y --no-install-recommends ca-certificates chromium chromium-sandbox libheif-examples fonts-liberation && rm -rf /var/lib/apt/lists/*
RUN useradd --create-home --uid 10001 backend && install -d -o backend -g backend /app
WORKDIR /app
COPY --from=build /out/ /usr/local/bin/
USER backend
EXPOSE 7001
CMD ["server", "--host", "0.0.0.0", "--port", "7001"]
