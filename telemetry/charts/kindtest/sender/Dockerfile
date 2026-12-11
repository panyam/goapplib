# The kind test's sender image. Build from the telemetry module's directory:
#   docker build -f charts/kindtest/sender/Dockerfile -t goapplib-kindtest-sender telemetry
FROM golang:1.27.5 AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 go build -trimpath -buildvcs=false -o /sender ./charts/kindtest/sender

FROM gcr.io/distroless/static-debian12:nonroot
COPY --from=build /sender /sender
ENTRYPOINT ["/sender"]
