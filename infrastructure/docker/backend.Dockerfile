FROM golang:1.27.4-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY cmd/ cmd/
COPY internal/ internal/
RUN CGO_ENABLED=0 go build -trimpath -o /out/commercehub ./cmd/commercehub

FROM alpine:3.22
RUN adduser -D commerce
WORKDIR /app
COPY --from=build /out/commercehub /usr/local/bin/commercehub
COPY infrastructure/migrations/ infrastructure/migrations/
COPY packages/contracts/ packages/contracts/
USER commerce
ENTRYPOINT ["commercehub"]
