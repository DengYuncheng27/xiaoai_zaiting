FROM golang:1.27.3-alpine AS builder
WORKDIR /src
COPY . .
RUN mkdir /private && CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /zaiting .

FROM scratch
COPY --from=builder /etc/ssl/certs/ca-certificates.crt /etc/ssl/certs/ca-certificates.crt
COPY --from=builder --chown=10001:10001 /private /data
COPY --from=builder /zaiting /zaiting
COPY LICENSES/ /licenses/
USER 10001:10001
EXPOSE 18562
ENTRYPOINT ["/zaiting"]
CMD ["-mode", "demo", "-listen", ":18562"]
