FROM golang:1.27.5-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
ARG VERSION=dev
RUN CGO_ENABLED=0 go build -trimpath -ldflags "-s -w -X main.version=$VERSION" -o /out/participants ./cmd/participants && mkdir -p /out/data

FROM scratch
COPY --from=build /etc/ssl/certs/ca-certificates.crt /etc/ssl/certs/
COPY --from=build /out/participants /participants
COPY --from=build --chown=65532:65532 /out/data /data
COPY LICENSE THIRD_PARTY.md /
USER 65532:65532
ENV PARTICIPANTS_DATA=/data PARTICIPANTS_ADDR=0.0.0.0:8321
VOLUME /data
EXPOSE 8321
HEALTHCHECK --interval=30s --timeout=6s CMD ["/participants", "health"]
ENTRYPOINT ["/participants"]
CMD ["serve"]
