FROM golang:1.26-alpine AS builder
WORKDIR /app/services/control-plane
COPY services/control-plane/go.mod services/control-plane/go.sum ./
RUN go mod download
COPY services/control-plane/ ./
RUN CGO_ENABLED=0 GOOS=linux go build -o /out/control-plane ./cmd/server

FROM alpine:3.20
RUN apk --no-cache add ca-certificates
WORKDIR /app
COPY --from=builder /out/control-plane /app/control-plane
ENV PORT=8080
EXPOSE 8080
CMD ["/app/control-plane"]
