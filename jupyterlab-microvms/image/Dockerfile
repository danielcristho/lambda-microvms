FROM public.ecr.aws/lambda/microvms:al2023-minimal AS wheels

RUN dnf install -y python3.12 \
    python3.12-pip \
    python3.12-devel \
    gcc-c++ \
    cmake && dnf clean all

RUN pip3.12 wheel --no-deps -w /wheels llama-cpp-python==0.3.38

FROM public.ecr.aws/lambda/microvms:al2023-minimal

RUN dnf install -y python3.12 \
    python3.12-pip \
    libgomp && dnf clean all

COPY --from=wheels /wheels /wheels

RUN pip3.12 install --no-cache-dir /wheels/*.whl "jupyterlab==4.*" && rm -rf /wheels

ARG MODEL_URL=https://huggingface.co/Qwen/Qwen2.5-1.5B-Instruct-GGUF/resolve/main/qwen2.5-1.5b-instruct-q4_k_m.gguf

RUN mkdir /models && curl -fsSL -o /models/qwen.gguf "$MODEL_URL"

COPY hooks.py qwen.py /app/
COPY notebooks /work

ENV PYTHONPATH=/app QWEN_MODEL=/models/qwen.gguf

EXPOSE 8080 9000

CMD ["python3.12", "/app/hooks.py"]
