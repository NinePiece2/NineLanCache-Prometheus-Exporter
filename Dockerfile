FROM golang:1.27-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/lancache-exporter .

FROM gcr.io/distroless/static-debian12:nonroot
COPY --from=build /out/lancache-exporter /lancache-exporter

ARG VERSION=dev
ARG BUILD_DATE
ARG VCS_REF

LABEL org.opencontainers.image.title="NineLanCache-Prometheus-Exporter" \
      org.opencontainers.image.description="Prometheus Exporter for NineLanCacheUI" \
      org.opencontainers.image.version="${VERSION}" \
      org.opencontainers.image.created="${BUILD_DATE}" \
      org.opencontainers.image.source="https://github.com/NinePiece2/NineLanCache-Prometheus-Exporter" \
      org.opencontainers.image.revision="${VCS_REF}" \
      org.opencontainers.image.licenses="MIT"

ENV VERSION=${VERSION}

EXPOSE 9469
ENTRYPOINT ["/lancache-exporter"]
