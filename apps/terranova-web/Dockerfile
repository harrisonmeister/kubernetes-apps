FROM golang:1.26-alpine AS build-env

WORKDIR /tmp/web-app

COPY . .

RUN apk update && apk upgrade --no-cache && apk add --no-cache ca-certificates && \
	go mod download && \
	CGO_ENABLED=0 GOOS=linux go build -o terranova-web-app

FROM scratch
# The feature flag provider calls https://features.octopus.com, so the image needs CA certs.
COPY --from=build-env /etc/ssl/certs/ca-certificates.crt /etc/ssl/certs/ca-certificates.crt
COPY --from=build-env /tmp/web-app/terranova-web-app /app/terranova-web

EXPOSE 8080
CMD ["/app/terranova-web"]