# Build stage: compile a static binary.
FROM golang:1.27 AS build
WORKDIR /src
COPY go.mod go.sum* ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/exchange ./cmd/exchange

# Run stage: no shell, no package manager, non-root user.
FROM gcr.io/distroless/static-debian12:nonroot
COPY --from=build /out/exchange /exchange
EXPOSE 8080
# Inside the container it must listen on all interfaces. The server has no
# authentication, so publish the port on localhost only (see README).
ENTRYPOINT ["/exchange", "-addr", ":8080"]
