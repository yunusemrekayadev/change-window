FROM node:24-alpine AS frontend
WORKDIR /app
COPY package.json package-lock.json ./
RUN npm ci --omit=dev

FROM golang:1.27.5-alpine AS source
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
COPY --from=frontend /app/node_modules/htmx.org/dist/htmx.min.js internal/web/static/htmx.min.js
COPY --from=frontend /app/node_modules/htmx.org/LICENSE internal/web/static/htmx-LICENSE.txt

FROM source AS verify

FROM source AS build
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/change-window ./cmd/change-window

FROM alpine:3.23 AS runtime
RUN addgroup -S -g 10001 window && adduser -S -D -H -u 10001 -G window window
COPY --from=build /out/change-window /usr/local/bin/change-window
USER 10001:10001
EXPOSE 8080
ENTRYPOINT ["/usr/local/bin/change-window"]
