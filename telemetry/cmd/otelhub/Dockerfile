# The otelhub image. Build from the telemetry module's directory:
#   docker build -f cmd/otelhub/Dockerfile -t goapplib-otelhub telemetry
FROM golang:1.27.5 AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 go build -trimpath -buildvcs=false -ldflags="-s -w" -o /otelhub ./cmd/otelhub

FROM gcr.io/distroless/static-debian12:nonroot
COPY --from=build /otelhub /otelhub
EXPOSE 4318 9464
ENTRYPOINT ["/otelhub"]
