FROM alpine:3.20

WORKDIR /app
COPY sso-service /app/sso-service

EXPOSE 8080

ENTRYPOINT ["/app/sso-service"]
