FROM golang:1.27.5 AS build
WORKDIR /src
COPY go.mod ./
COPY *.go ./
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /bookings .

FROM scratch
COPY --from=build /bookings /bookings
USER 65532:65532
ENTRYPOINT ["/bookings"]
