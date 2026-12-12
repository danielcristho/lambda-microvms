FROM --platform=$BUILDPLATFORM public.ecr.aws/docker/library/golang:1.26-alpine AS builder

WORKDIR /src

COPY . .

# Downloads only the modules the server needs, not all of the CDK dependencies in go.mod.
RUN CGO_ENABLED=0 GOOS=linux GOARCH=arm64 go build -ldflags="-s -w" -o /main ./cmd/microvm

FROM public.ecr.aws/lambda/microvms:al2023-minimal

WORKDIR /app

COPY --from=builder /main /app/main

EXPOSE 8080 9000

CMD ["/app/main"]
