# syntax=docker/dockerfile:1

FROM node:26-bookworm-slim AS web-build
WORKDIR /src/web
COPY web/package.json web/pnpm-lock.yaml web/pnpm-workspace.yaml ./
# Node 25+ no longer ships corepack; install the pnpm that packageManager pins.
RUN npm install -g "$(node -p "require('./package.json').packageManager")"
RUN pnpm install --frozen-lockfile
COPY web/ ./
# The type check covers a web test that reads the Go SDK's shared cell-order fixture.
COPY sdk/plugin/testdata/ /src/sdk/plugin/testdata/
RUN pnpm build

FROM golang:1.27.5-bookworm AS go-build
WORKDIR /src
# The root module replaces github.com/charlesng35/shellcn/sdk with the nested
# ./sdk module, so its go.mod must be present before `go mod download`.
COPY go.mod go.sum ./
COPY sdk/go.mod sdk/go.sum ./sdk/
RUN go mod download
COPY . .
COPY --from=web-build /src/web/dist ./web/dist
ARG VERSION=v0.1.0-dev
RUN CGO_ENABLED=0 GOOS=linux go build -trimpath \
    -ldflags "-s -w -X main.version=${VERSION}" -o /out/shellcn ./cmd/server
RUN mkdir -p /out/data

FROM gcr.io/distroless/static-debian12:nonroot
COPY --from=go-build --chown=nonroot:nonroot /out/data /data
COPY --from=go-build /out/shellcn /shellcn
WORKDIR /data
EXPOSE 8081
ENTRYPOINT ["/shellcn"]
