FROM golang:1.27.5-alpine AS build
ARG SERVICE
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY cmd ./cmd
COPY internal ./internal
RUN CGO_ENABLED=0 go build -trimpath -o /app ./cmd/${SERVICE}

FROM alpine:3.23
RUN addgroup -S app && adduser -S -G app app
COPY --from=build /app /usr/local/bin/app
USER app
ENTRYPOINT ["/usr/local/bin/app"]
