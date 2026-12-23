FROM golang:1.27.5-alpine AS build
ARG VERSION=dev
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 go build -ldflags "-s -w -X main.version=${VERSION}" -o /out/agent-manager .

FROM alpine:3.25
LABEL io.modelcontextprotocol.server.name="io.github.wainmann/agent-manager"
RUN apk add --no-cache ca-certificates git tmux \
    && adduser -D agent
COPY --from=build /out/agent-manager /usr/local/bin/agent-manager
USER agent
ENTRYPOINT ["agent-manager", "mcp"]
