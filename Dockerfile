# Control plane image. Sessions themselves run in sibling containers,
# which is why the docker CLI and socket are mounted (see compose).
FROM golang:1.27-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 go build -trimpath -o /out/proofrun ./cmd/proofrun

FROM alpine:3.21
RUN apk add --no-cache git docker-cli bash ca-certificates
COPY --from=build /out/proofrun /usr/local/bin/proofrun
ENV PROOFRUN_DATA=/data
VOLUME /data
EXPOSE 7766
ENTRYPOINT ["proofrun"]
CMD ["up", "--listen", ":7766"]
