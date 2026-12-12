FROM --platform=$BUILDPLATFORM public.ecr.aws/docker/library/golang:1.26-alpine AS builder

WORKDIR /src

COPY go.mod go.sum ./
COPY cmd/agent ./cmd/agent

RUN CGO_ENABLED=0 GOOS=linux GOARCH=arm64 go build -ldflags="-s -w" -o /agent ./cmd/agent

FROM public.ecr.aws/docker/library/golang:1.26 AS go

FROM public.ecr.aws/lambda/microvms:al2023-minimal

RUN dnf install -y libicu krb5-libs openssl-libs zlib tar gzip git findutils which \
    && dnf clean all

COPY runner-version /tmp/runner-version

RUN v=$(cat /tmp/runner-version) && mkdir /runner \
    && curl -fsSL "https://github.com/actions/runner/releases/download/v$v/actions-runner-linux-arm64-$v.tar.gz" \
       | tar -xz -C /runner

COPY --from=go /usr/local/go /usr/local/go

ENV PATH=/usr/local/go/bin:/root/go/bin:$PATH \
    RUNNER_ALLOW_RUNASROOT=1

COPY warm /warm

RUN cd /warm && go build ./workload ./cmd/... && go test -run '^$' ./workload ./cmd/... && rm -rf /warm

COPY --from=builder /agent /agent

EXPOSE 9000

CMD ["/agent"]
