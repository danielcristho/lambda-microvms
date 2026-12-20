FROM public.ecr.aws/lambda/microvms:al2023-minimal AS builder

RUN dnf install -y tar gzip && dnf clean all \
    && curl -LsSf https://astral.sh/uv/install.sh | env UV_INSTALL_DIR=/usr/local/bin sh

ENV UV_PYTHON_INSTALL_DIR=/opt/python UV_PROJECT_ENVIRONMENT=/opt/venv

COPY pyproject.toml uv.lock .python-version /build/
RUN cd /build && uv sync --frozen --no-dev --no-install-project --no-cache

FROM public.ecr.aws/lambda/microvms:al2023-minimal AS agent

COPY --from=builder /opt/python /opt/python
COPY --from=builder /opt/venv /opt/venv
COPY server.py tools.py sandbox.py /app/

WORKDIR /app
EXPOSE 8080 9000

CMD ["/opt/venv/bin/opentelemetry-instrument", "/opt/venv/bin/python", "/app/server.py"]
