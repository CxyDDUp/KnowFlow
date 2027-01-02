FROM golang:1.27.3-alpine AS build
WORKDIR /source
COPY go.mod go.sum ./
RUN go mod download
COPY cmd cmd
COPY internal internal
RUN CGO_ENABLED=0 go build -trimpath -o /out/ ./cmd/...

FROM node:24-alpine AS client
WORKDIR /web
COPY web/package*.json ./
RUN npm ci --no-audit --fetch-retries=2
COPY web/ .
RUN npm run build

FROM nginx:alpine AS web
COPY --from=client /web/dist /srv
COPY deploy/nginx.conf /etc/nginx/nginx.conf
USER 101:101
EXPOSE 8443
ENTRYPOINT ["nginx", "-g", "daemon off;"]

FROM scratch AS server
COPY --from=build /etc/ssl/certs/ca-certificates.crt /etc/ssl/certs/ca-certificates.crt
COPY --from=build /out/ /app/
USER 10001:10001
WORKDIR /app
EXPOSE 8080
CMD ["/app/api"]
