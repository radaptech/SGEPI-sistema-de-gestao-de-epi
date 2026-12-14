# Imagem do SDR de IA. No Railway, crie um serviço com "Root Directory" = sdr-agente.
FROM golang:1.25-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 GOOS=linux go build -ldflags="-w -s" -o /sdr .

FROM alpine:3.22
RUN apk --no-cache add ca-certificates
COPY --from=build /sdr /sdr
ENV SDR_PASTA_DADOS=/dados
EXPOSE 8090
CMD ["/sdr"]
