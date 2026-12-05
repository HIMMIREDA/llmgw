# syntax=docker/dockerfile:1

FROM golang:1.27.4-alpine AS build
WORKDIR /src

COPY go.mod go.sum ./
RUN go mod download

COPY . .
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/llmgw ./cmd/llmgw

FROM gcr.io/distroless/static-debian13:nonroot
COPY --from=build /out/llmgw /llmgw
COPY deploy/config.docker.yaml /etc/llmgw/config.yaml
ENV CONFIG_PATH=/etc/llmgw/config.yaml
EXPOSE 8080
USER nonroot:nonroot
ENTRYPOINT ["/llmgw"]
