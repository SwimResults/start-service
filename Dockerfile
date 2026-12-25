# syntax=docker/dockerfile:1

# CI builds the program, so the image only needs to run it
FROM alpine:3.25

WORKDIR /app

COPY start-service /app/service
RUN chmod +x /app/service
RUN mkdir /app/logs

ENV SR_START_PORT=8080
ENV TZ=Europe/Berlin

RUN apk add --no-cache ca-certificates tzdata
RUN ln -s /usr/share/zoneinfo/Europe/Berlin /etc/localtime

EXPOSE 8080

ENTRYPOINT [ "./service" ]
