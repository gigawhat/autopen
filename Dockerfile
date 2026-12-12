FROM golang:1.27 AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
# CGO off: the distroless static base has no libc, a cgo binary would not run (A-29).
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/autopen ./cmd/autopen

FROM gcr.io/distroless/static-debian12:nonroot
COPY --from=build /out/autopen /autopen
EXPOSE 8080
USER nonroot:nonroot
ENTRYPOINT ["/autopen"]
