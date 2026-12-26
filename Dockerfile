FROM --platform=$BUILDPLATFORM node:24-bookworm-slim AS ui
WORKDIR /src
COPY package*.json ./
RUN npm ci --no-audit
COPY *.tsx *.ts index.html style.css cache.mjs tsconfig.json ./
COPY public public
RUN npm run build
FROM --platform=$BUILDPLATFORM golang:1.27-alpine AS api
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY *.go ./
COPY migrations migrations
COPY internal internal
COPY scripts/grants.sql scripts/grants.sql
ARG TARGETOS TARGETARCH
RUN CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH go build -trimpath -o /scheduler .
FROM alpine:3.22
RUN apk add --no-cache ca-certificates
WORKDIR /app
COPY --from=ui /src/dist dist
COPY --from=api /scheduler /app/scheduler
USER 65532:65532
ENTRYPOINT ["/app/scheduler"]
