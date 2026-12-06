FROM golang:1.26-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY backend ./backend
RUN CGO_ENABLED=0 go build -trimpath -o /out/chainlens ./backend/cmd/api

FROM alpine:3.23
RUN apk add --no-cache ca-certificates
COPY --from=build /out/chainlens /usr/local/bin/chainlens
USER 65532:65532
ENTRYPOINT ["/usr/local/bin/chainlens"]
