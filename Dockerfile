FROM golang:1.27-bookworm AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN go build -trimpath -ldflags="-s -w" -o /out/codeweft ./cmd/codeweft

FROM golang:1.27-bookworm
ENV HOME=/tmp GOCACHE=/tmp/go-build GOMODCACHE=/tmp/go-mod
RUN git config --system --add safe.directory /project
COPY --from=build /out/codeweft /usr/local/bin/codeweft
USER 65532:65532
ENTRYPOINT ["codeweft"]
CMD ["help"]
