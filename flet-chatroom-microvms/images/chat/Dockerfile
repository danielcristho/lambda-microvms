FROM public.ecr.aws/lambda/microvms:al2023-minimal AS builder

ARG PYTHON=3.14

RUN dnf install -y tar gzip && dnf clean all \
    && curl -LsSf https://astral.sh/uv/install.sh | env UV_INSTALL_DIR=/usr/local/bin sh

ENV UV_PYTHON_INSTALL_DIR=/opt/python

RUN uv venv --python "$PYTHON" /opt/venv \
    && uv pip install --python /opt/venv --no-cache websockets boto3 "pyjwt[crypto]"

FROM public.ecr.aws/lambda/microvms:al2023-minimal as app

COPY --from=builder /opt/python /opt/python
COPY --from=builder /opt/venv /opt/venv
COPY server.py room.py hooks.py storage.py auth.py game.py /app/

EXPOSE 8080 9000

CMD ["/opt/venv/bin/python", "-u", "/app/server.py"]
