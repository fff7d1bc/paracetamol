# docker.io/library/ubuntu:resolute-20261105.1 (26.04), multi-architecture index resolved 2026-11-13.
ARG ROCM_RUNTIME_IMAGE=localhost/paracetamol:runtime-ubuntu26.04-rocm10.1-r6
ARG ROCM_BASE_IMAGE=localhost/paracetamol:base-ubuntu26.04-rocm10.1-torch2.14-r10
ARG UBUNTU_IMAGE=docker.io/library/ubuntu@sha256:66b8084a0d45bd4877992bd38e04b51bfa99bd57293364cb6391fb674771846e
ARG ROCM_PACKAGE_INDEX=https://stable.repo.amd.com/rocm/whl-next/
ARG ROCM_VERSION=10.1.0
ARG TORCH_VERSION=2.14.0
# AMD's documented ROCm 10.1 PyTorch 2.14 tuple uses this exact alpha-labeled wheel.
ARG TORCHVISION_VERSION=0.29.0a0
ARG TORCHAUDIO_VERSION=2.11.0.3
ARG LLAMA_CPP_COMMIT=e300919cc704ddde3a8a8346a8714f57eeeee71b
ARG GUFO_SOURCE_COMMIT=0260e1162f8713caee4d3f4ff77e017de7165f9c

FROM ${UBUNTU_IMAGE} AS content-tools

ARG PIP_NO_CACHE_DIR=true
ARG PIP_CACHE_DIR=/var/cache/paracetamol/pip
ENV DEBIAN_FRONTEND=noninteractive \
    VIRTUAL_ENV=/opt/venv \
    PATH=/opt/venv/bin:${PATH} \
    PYTHONUNBUFFERED=1 \
    PYTHONDONTWRITEBYTECODE=1 \
    PIP_DISABLE_PIP_VERSION_CHECK=1

RUN apt-get update && \
    apt-get install -y --no-install-recommends \
        ca-certificates \
        python3 \
        python3-venv && \
    rm -rf /var/lib/apt/lists/* && \
    python3 -m venv "${VIRTUAL_ENV}"

COPY containers/content_tools/requirements.txt /opt/content-requirements.txt
RUN python -m pip install \
        --requirement /opt/content-requirements.txt && \
    python -m pip check

COPY containers/content_tools/download.py \
    /opt/paracetamol/container_download.py
RUN chmod 0644 /opt/paracetamol/container_download.py

LABEL org.opencontainers.image.title="Paracetamol content tools" \
      org.opencontainers.image.description="Pinned download utilities for Paracetamol content"

FROM ${UBUNTU_IMAGE} AS rocm-runtime

ARG ROCM_VERSION
ARG ROCM_PACKAGE_INDEX
ARG PIP_NO_CACHE_DIR=true
ARG PIP_CACHE_DIR=/var/cache/paracetamol/pip
ENV DEBIAN_FRONTEND=noninteractive \
    VIRTUAL_ENV=/opt/venv \
    PATH=/opt/venv/bin:${PATH} \
    PIP_DISABLE_PIP_VERSION_CHECK=1

RUN apt-get update && \
    apt-get install -y --no-install-recommends \
        ca-certificates \
        libatomic1 \
        libnuma1 \
        python3 \
        python3-venv && \
    rm -rf /var/lib/apt/lists/* && \
    python3 -m venv "${VIRTUAL_ENV}" && \
    python -m pip install \
        --index-url "${ROCM_PACKAGE_INDEX}" \
        "rocm[libraries,device-gfx1150,device-gfx1151,device-gfx1200,device-gfx1201]==${ROCM_VERSION}" && \
    python -m pip check

LABEL org.opencontainers.image.title="Paracetamol ROCm runtime" \
      org.opencontainers.image.description="Shared minimal ROCm runtime for locally built Paracetamol images" \
      io.github.fff7d1bc.paracetamol.rocm.version="${ROCM_VERSION}" \
      io.github.fff7d1bc.paracetamol.gpu.targets="gfx1150,gfx1151,gfx1200,gfx1201"

FROM ${ROCM_RUNTIME_IMAGE} AS rocm-base

ARG ROCM_VERSION
ARG ROCM_PACKAGE_INDEX
ARG TORCH_VERSION
ARG TORCHVISION_VERSION
ARG TORCHAUDIO_VERSION
ARG PIP_NO_CACHE_DIR=true
ARG PIP_CACHE_DIR=/var/cache/paracetamol/pip
ENV DEBIAN_FRONTEND=noninteractive \
    VIRTUAL_ENV=/opt/venv \
    PATH=/opt/venv/bin:${PATH} \
    PYTHONUNBUFFERED=1 \
    PYTHONDONTWRITEBYTECODE=1 \
    PIP_DISABLE_PIP_VERSION_CHECK=1 \
    HOME=/data/home \
    XDG_CACHE_HOME=/data/cache \
    HF_HOME=/data/cache/huggingface \
    TORCH_HOME=/data/cache/torch

RUN apt-get update && \
    apt-get install -y --no-install-recommends \
        build-essential \
        ffmpeg \
        git \
        libgl1 \
        libglib2.0-0t64 \
        python3-dev \
        python3-pip && \
    git config --system init.defaultBranch main && \
    rm -rf /var/lib/apt/lists/*

COPY containers/python_base/requirements.txt /opt/python-bootstrap-requirements.txt
RUN python -m pip install \
        --requirement /opt/python-bootstrap-requirements.txt && \
    python -m pip check

RUN python -m pip install \
        --constraint /opt/python-bootstrap-requirements.txt \
        --index-url "${ROCM_PACKAGE_INDEX}" \
        "torch[device-gfx1150,device-gfx1151,device-gfx1200,device-gfx1201]==${TORCH_VERSION}+rocm${ROCM_VERSION}" \
        "torchvision[device-gfx1150,device-gfx1151,device-gfx1200,device-gfx1201]==${TORCHVISION_VERSION}+rocm${ROCM_VERSION}" \
        "torchaudio==${TORCHAUDIO_VERSION}+rocm${ROCM_VERSION}" && \
    python -m pip check

COPY containers/content_tools/download.py \
    /opt/paracetamol/container_download.py
RUN chmod 0644 /opt/paracetamol/container_download.py

FROM ${ROCM_BASE_IMAGE} AS comfyui

ARG ROCM_VERSION
ARG TORCH_VERSION
ARG PIP_NO_CACHE_DIR=true
ARG PIP_CACHE_DIR=/var/cache/paracetamol/pip
ARG COMFYUI_VERSION=0.28.0
ARG COMFYUI_COMMIT=700821e1364eaab0e8f21c538a2131719fec57bf

WORKDIR /opt
RUN git init ComfyUI && \
    cd ComfyUI && \
    git remote add origin https://github.com/Comfy-Org/ComfyUI.git && \
    git fetch --depth=1 origin "${COMFYUI_COMMIT}" && \
    git checkout --detach FETCH_HEAD && \
    test "$(git rev-parse HEAD)" = "${COMFYUI_COMMIT}" && \
    rm -rf .git

COPY applications/comfyui/constraints.txt /opt/comfyui-constraints.txt
RUN python -m pip install \
        --constraint /opt/python-bootstrap-requirements.txt \
        --constraint /opt/comfyui-constraints.txt \
        --requirement /opt/ComfyUI/requirements.txt \
        --requirement /opt/ComfyUI/manager_requirements.txt && \
    python -m pip check

COPY applications/comfyui/patch_manager.py \
    /opt/paracetamol/patch_comfyui_manager.py
RUN python /opt/paracetamol/patch_comfyui_manager.py && \
    python -m compileall -q \
        /opt/venv/lib/python3.14/site-packages/comfyui_manager

ARG COMFYUI_GGUF_COMMIT=6ea2651e7df66d7585f6ffee804b20e92fb38b8a
RUN python -m pip install \
        --constraint /opt/python-bootstrap-requirements.txt \
        "gguf==0.19.0" \
        "protobuf==7.35.1" && \
    mkdir -p /opt/paracetamol/custom_nodes && \
    git init /opt/paracetamol/custom_nodes/ComfyUI-GGUF && \
    cd /opt/paracetamol/custom_nodes/ComfyUI-GGUF && \
    git remote add origin https://github.com/city96/ComfyUI-GGUF.git && \
    git fetch --depth=1 origin "${COMFYUI_GGUF_COMMIT}" && \
    git checkout --detach FETCH_HEAD && \
    test "$(git rev-parse HEAD)" = "${COMFYUI_GGUF_COMMIT}" && \
    rm -rf .git && \
    python -m pip check

ARG RGTHREE_COMMIT=6b76ee6f2c5a007710b5a16f97c94330d6ecc871
RUN git init /opt/paracetamol/custom_nodes/rgthree-comfy && \
    cd /opt/paracetamol/custom_nodes/rgthree-comfy && \
    git remote add origin https://github.com/rgthree/rgthree-comfy.git && \
    git fetch --depth=1 origin "${RGTHREE_COMMIT}" && \
    git checkout --detach FETCH_HEAD && \
    test "$(git rev-parse HEAD)" = "${RGTHREE_COMMIT}" && \
    test -f requirements.txt && \
    test ! -s requirements.txt && \
    python -c \
        'import tomllib; assert tomllib.load(open("pyproject.toml", "rb"))["project"]["dependencies"] == []' && \
    mkdir -p /usr/share/licenses/paracetamol/rgthree-comfy && \
    cp LICENSE /usr/share/licenses/paracetamol/rgthree-comfy/LICENSE && \
    rm -rf .git

COPY applications/comfyui/entrypoint.sh /usr/local/bin/paracetamol-entrypoint
COPY containers/common/profile.py /opt/paracetamol/container_profile.py
COPY applications/comfyui/extra-model-paths.yaml \
    /opt/paracetamol/extra_model_paths.yaml
RUN chmod 0755 /usr/local/bin/paracetamol-entrypoint && \
    chmod 0644 \
        /opt/paracetamol/container_profile.py \
        /opt/paracetamol/patch_comfyui_manager.py \
        /opt/paracetamol/extra_model_paths.yaml && \
    mkdir -p /data /tmp/comfy && \
    chmod 1777 /tmp/comfy

LABEL org.opencontainers.image.title="Paracetamol local ROCm application image" \
      org.opencontainers.image.description="Locally built ROCm application image for AMD Strix Point, Strix Halo, and RDNA 4 Radeon GPUs" \
      org.opencontainers.image.licenses="BSD-3-Clause AND GPL-3.0-only AND Apache-2.0 AND MIT" \
      org.opencontainers.image.version="${COMFYUI_VERSION}" \
      org.opencontainers.image.revision="${COMFYUI_COMMIT}" \
      io.github.fff7d1bc.paracetamol.rocm.version="${ROCM_VERSION}" \
      io.github.fff7d1bc.paracetamol.pytorch.version="${TORCH_VERSION}" \
      io.github.fff7d1bc.paracetamol.gpu.targets="gfx1150,gfx1151,gfx1200,gfx1201" \
      io.github.fff7d1bc.paracetamol.comfyui-gguf.revision="${COMFYUI_GGUF_COMMIT}" \
      io.github.fff7d1bc.paracetamol.comfyui-gguf.license="Apache-2.0" \
      io.github.fff7d1bc.paracetamol.rgthree-comfy.revision="${RGTHREE_COMMIT}" \
      io.github.fff7d1bc.paracetamol.rgthree-comfy.license="MIT"

WORKDIR /opt/ComfyUI
EXPOSE 8188
STOPSIGNAL SIGINT
ENTRYPOINT ["/usr/local/bin/paracetamol-entrypoint"]

# Native applications remain independent of the PyTorch image while sharing
# one minimal ROCm runtime and one exact build-only ROCm development layer.
FROM ${ROCM_RUNTIME_IMAGE} AS native-rocm-sdk

ARG DEBIAN_FRONTEND=noninteractive
ARG ROCM_VERSION
ARG ROCM_PACKAGE_INDEX
ARG PIP_NO_CACHE_DIR=true
ARG PIP_CACHE_DIR=/var/cache/paracetamol/pip

ENV VIRTUAL_ENV=/opt/venv \
    PATH=/opt/venv/bin:${PATH} \
    PIP_DISABLE_PIP_VERSION_CHECK=1

RUN apt-get update && \
    apt-get install -y --no-install-recommends \
        build-essential \
        git \
        python3-pip && \
    git config --system init.defaultBranch main && \
    rm -rf /var/lib/apt/lists/* && \
    python -m pip install \
        --index-url "${ROCM_PACKAGE_INDEX}" \
        "rocm[devel]==${ROCM_VERSION}" && \
    python -m pip check && \
    rocm-sdk init && \
    test -x "$(rocm-sdk path --bin)/hipcc" && \
    test -d "$(rocm-sdk path --cmake)"

FROM native-rocm-sdk AS llama-rocm-sdk

ARG DEBIAN_FRONTEND=noninteractive
ARG GLSLC_VERSION=2026.1-1
ARG VULKAN_VERSION=1.4.341.0-1
ARG SPIRV_HEADERS_VERSION=1.6.1+1.4.341.0-1

RUN apt-get update && \
    apt-get install -y --no-install-recommends \
        cmake \
        curl \
        libcurl4-openssl-dev \
        libomp-dev \
        "libvulkan-dev=${VULKAN_VERSION}" \
        ninja-build \
        "glslc=${GLSLC_VERSION}" \
        "spirv-headers=${SPIRV_HEADERS_VERSION}" && \
    rm -rf /var/lib/apt/lists/*

FROM llama-rocm-sdk AS llama-builder

ARG LLAMA_CPP_COMMIT

WORKDIR /opt/llama.cpp
COPY applications/llama-cpp/hip-apu-host-buffer.patch \
    /opt/paracetamol/llama-hip-apu-host-buffer.patch
COPY applications/llama-cpp/quantized-kv-flash-attention.patch \
    /opt/paracetamol/llama-quantized-kv-flash-attention.patch
COPY applications/llama-cpp/hip-strix-halo-tiled-gdn.patch \
    /opt/paracetamol/llama-hip-strix-halo-tiled-gdn.patch
COPY applications/llama-cpp/hip-strix-halo-graph-recapture.patch \
    /opt/paracetamol/llama-hip-strix-halo-graph-recapture.patch
COPY applications/llama-cpp/qwen4exp-direct-reader.patch \
    /opt/paracetamol/llama-qwen4exp-direct-reader.patch
COPY applications/llama-cpp/hip-qwen4exp-qsa-kernels.patch \
    /opt/paracetamol/llama-hip-qwen4exp-qsa-kernels.patch
COPY applications/llama-cpp/hip-qwen4exp-graph-optimizations.patch \
    /opt/paracetamol/llama-hip-qwen4exp-graph-optimizations.patch
COPY applications/llama-cpp/hip-qwen4exp-pipeline.patch \
    /opt/paracetamol/llama-hip-qwen4exp-pipeline.patch
COPY applications/llama-cpp/hip-mmq-activation-sum-compat.patch \
    /opt/paracetamol/llama-hip-mmq-activation-sum-compat.patch
COPY applications/llama-cpp/topk-moe-boundaries.patch \
    /opt/paracetamol/llama-topk-moe-boundaries.patch
COPY applications/llama-cpp/hip-qwen4exp-decode.patch \
    /opt/paracetamol/llama-hip-qwen4exp-decode.patch
COPY applications/llama-cpp/qwen4exp-mmq-scheduling.patch \
    /opt/paracetamol/llama-qwen4exp-mmq-scheduling.patch
COPY applications/llama-cpp/process-allocation-policy.patch \
    /opt/paracetamol/llama-process-allocation-policy.patch
COPY applications/llama-cpp/test-mmq-activation-sum.cpp \
    applications/llama-cpp/build-mmq-activation-sum-test.sh /opt/paracetamol/
RUN git init . && \
    git remote add origin https://github.com/ggml-org/llama.cpp.git && \
    git fetch --depth=1 origin "${LLAMA_CPP_COMMIT}" && \
    git checkout --detach FETCH_HEAD && \
    test "$(git rev-parse HEAD)" = "${LLAMA_CPP_COMMIT}" && \
    git submodule update --init --recursive --depth=1 && \
    git apply --check /opt/paracetamol/llama-hip-apu-host-buffer.patch && \
    git apply /opt/paracetamol/llama-hip-apu-host-buffer.patch && \
    git apply --check /opt/paracetamol/llama-quantized-kv-flash-attention.patch && \
    git apply /opt/paracetamol/llama-quantized-kv-flash-attention.patch && \
    git apply --check /opt/paracetamol/llama-qwen4exp-direct-reader.patch && \
    git apply /opt/paracetamol/llama-qwen4exp-direct-reader.patch && \
    git apply --check /opt/paracetamol/llama-process-allocation-policy.patch && \
    git apply /opt/paracetamol/llama-process-allocation-policy.patch && \
    git apply --check /opt/paracetamol/llama-hip-strix-halo-graph-recapture.patch && \
    git apply /opt/paracetamol/llama-hip-strix-halo-graph-recapture.patch && \
    git apply --check /opt/paracetamol/llama-hip-strix-halo-tiled-gdn.patch && \
    git apply /opt/paracetamol/llama-hip-strix-halo-tiled-gdn.patch && \
    git apply --check /opt/paracetamol/llama-hip-qwen4exp-qsa-kernels.patch && \
    git apply /opt/paracetamol/llama-hip-qwen4exp-qsa-kernels.patch && \
    git apply --check /opt/paracetamol/llama-hip-qwen4exp-pipeline.patch && \
    git apply /opt/paracetamol/llama-hip-qwen4exp-pipeline.patch && \
    git apply --check /opt/paracetamol/llama-hip-qwen4exp-graph-optimizations.patch && \
    git apply /opt/paracetamol/llama-hip-qwen4exp-graph-optimizations.patch && \
    git apply --check /opt/paracetamol/llama-hip-mmq-activation-sum-compat.patch && \
    git apply /opt/paracetamol/llama-hip-mmq-activation-sum-compat.patch && \
    git apply --check /opt/paracetamol/llama-topk-moe-boundaries.patch && \
    git apply /opt/paracetamol/llama-topk-moe-boundaries.patch && \
    git apply --check /opt/paracetamol/llama-hip-qwen4exp-decode.patch && \
    git apply /opt/paracetamol/llama-hip-qwen4exp-decode.patch && \
    git apply --check /opt/paracetamol/llama-qwen4exp-mmq-scheduling.patch && \
    git apply /opt/paracetamol/llama-qwen4exp-mmq-scheduling.patch && \
    bash /opt/paracetamol/build-mmq-activation-sum-test.sh \
        /opt/llama.cpp /tmp/mmq-activation-sum-test && \
    rocm_root="$(rocm-sdk path --root)" && \
    site_packages="$(python -c \
        'import sysconfig; print(sysconfig.get_paths()["purelib"])')" && \
    cmake -S . -B build -G Ninja \
        -DGGML_HIP=ON \
        -DGGML_VULKAN=ON \
        "-DGPU_TARGETS=gfx1150;gfx1151;gfx1200;gfx1201" \
        -DGGML_RPC=OFF \
        -DLLAMA_BUILD_TESTS=OFF \
        -DLLAMA_BUILD_EXAMPLES=OFF \
        -DLLAMA_BUILD_SERVER=ON \
        -DLLAMA_BUILD_UI=OFF \
        -DLLAMA_USE_PREBUILT_UI=OFF \
        -DLLAMA_CONNECT=OFF \
        -DCMAKE_BUILD_TYPE=Release \
        -DCMAKE_INSTALL_PREFIX=/opt/llama-install \
        "-DCMAKE_PREFIX_PATH=$(rocm-sdk path --cmake)" \
        "-DCMAKE_BUILD_RPATH=${rocm_root}/lib" \
        "-DCMAKE_INSTALL_RPATH=${site_packages}/_rocm_sdk_core/lib;${site_packages}/_rocm_sdk_libraries/lib" && \
    cmake --build build --config Release && \
    cmake --install build --config Release && \
    find /opt/llama-install/bin -type f \
        ! -name llama-cli \
        ! -name llama-server \
        ! -name llama-bench \
        -delete && \
    rm -rf \
        /opt/llama-install/include \
        /opt/llama-install/lib/cmake \
        /opt/llama-install/lib/pkgconfig && \
    mkdir -p /opt/llama-install/share/licenses/paracetamol/llama-cpp && \
    cp LICENSE \
        /opt/llama-install/share/licenses/paracetamol/llama-cpp/LICENSE

COPY applications/llama-cpp/test-native-policy.cpp /opt/paracetamol/test-llama-native-policy.cpp
RUN c++ -O2 -std=c++17 -Icommon -Isrc -Iinclude -Iggml/include -Ivendor \
        /opt/paracetamol/test-llama-native-policy.cpp \
        -L/opt/llama-install/lib -Wl,-rpath,/opt/llama-install/lib \
        -lllama-common -lllama -lggml -lggml-base -pthread \
        -o /tmp/test-llama-native-policy && \
    LD_LIBRARY_PATH=/opt/llama-install/lib /tmp/test-llama-native-policy

# This checks the independent routing oracle without initializing a GPU.
# Hardware acceptance separately runs the extracted production helper.
COPY applications/llama-cpp/test-qwen4exp-routing.cpp \
    applications/llama-cpp/build-routing-test.sh /opt/paracetamol/
RUN ROUTING_CPU_ONLY=1 bash /opt/paracetamol/build-routing-test.sh \
        /opt/llama.cpp /tmp/qwen4exp-routing-test && \
    /tmp/qwen4exp-routing-test/test-qwen4exp-routing-cpu

# CPU checks the rollback-state oracle. Hardware acceptance also requires the
# allocated ROCm matcher and observed kernels, not numerical fallback alone.
COPY applications/llama-cpp/test-qwen4exp-conv-rollback.cpp \
    applications/llama-cpp/build-conv-rollback-test.sh /opt/paracetamol/
RUN bash /opt/paracetamol/build-conv-rollback-test.sh \
        /opt/llama.cpp /opt/llama-install/lib /tmp/conv-rollback-test && \
    LD_LIBRARY_PATH=/opt/llama-install/lib \
        /tmp/conv-rollback-test/test-qwen4exp-conv-rollback --cpu

# Keep server-only telemetry after the native build so a reporting change does
# not invalidate the accepted GPU kernel compilation or its numerical identity.
COPY applications/llama-cpp/server-speculative-metrics.patch \
    /opt/paracetamol/llama-server-speculative-metrics.patch
COPY applications/llama-cpp/test-server-speculative-metrics.cpp \
    /opt/paracetamol/test-server-speculative-metrics.cpp
RUN git apply --check /opt/paracetamol/llama-server-speculative-metrics.patch && \
    git apply /opt/paracetamol/llama-server-speculative-metrics.patch && \
    cmake --build build --config Release --target llama-server && \
    cmake --install build --config Release && \
    find /opt/llama-install/bin -type f \
        ! -name llama-cli ! -name llama-server ! -name llama-bench -delete && \
    rm -rf /opt/llama-install/include /opt/llama-install/lib/cmake \
        /opt/llama-install/lib/pkgconfig && \
    c++ -O2 -std=c++17 -ffunction-sections -fdata-sections \
        -Itools/server -Itools/mtmd -Icommon -Isrc -Iinclude -Iggml/include -Ivendor \
        /opt/paracetamol/test-server-speculative-metrics.cpp \
        tools/server/server-common.cpp common/json.cpp \
        -L/opt/llama-install/lib -Wl,-rpath,/opt/llama-install/lib \
        -Wl,--gc-sections -lggml-base -pthread \
        -o /tmp/test-server-speculative-metrics && \
    LD_LIBRARY_PATH=/opt/llama-install/lib /tmp/test-server-speculative-metrics

# PR 30220, frozen at 73647e8ade6fb4293d221c4b92aafb7e82976418.
# Only its two quality-guarantee comment lines are locally qualified; code and
# global cache-consecutivity guards remain exactly those of the pinned source.
# Keep this common-only correction after the reviewed native build: the patch
# fills draft logical-position holes, without changing target/GPU arithmetic.
# A private index prevents source checks from refreshing build-info's index
# dependency. Ordinary Ninja regeneration and install-time RPATH remain intact.
COPY applications/llama-cpp/dflash-mtmd-position-gap.patch \
    /opt/paracetamol/llama-dflash-mtmd-position-gap.patch
RUN printf '%s\n' \
        'c299f24df7c580ccbe013224dbba50c6adc64eaf513afff918c9f5d8cebce91d  /opt/paracetamol/llama-dflash-mtmd-position-gap.patch' \
        | sha256sum -c - && \
    export GIT_OPTIONAL_LOCKS=0 \
        GIT_INDEX_FILE=/tmp/paracetamol-dflash-position-gap.index && \
    test ! -e "$GIT_INDEX_FILE" && \
    git read-tree HEAD && \
    git apply --check /opt/paracetamol/llama-dflash-mtmd-position-gap.patch && \
    git apply /opt/paracetamol/llama-dflash-mtmd-position-gap.patch && \
    cmake --build build --config Release \
        --target llama-common llama-server llama-cli llama-bench && \
    cmake --install build --config Release && \
    find /opt/llama-install/bin -type f \
        ! -name llama-cli ! -name llama-server ! -name llama-bench -delete && \
    rm -rf /opt/llama-install/include /opt/llama-install/lib/cmake \
        /opt/llama-install/lib/pkgconfig && \
    LD_LIBRARY_PATH=/opt/llama-install/lib /tmp/test-llama-native-policy && \
    LD_LIBRARY_PATH=/opt/llama-install/lib /tmp/test-server-speculative-metrics && \
    git add --update -- . && \
    git add -- common include src ggml tools tests && \
    test "$(git write-tree)" = 3feef8890541d6aea680114e71b56599841b268d


FROM ${ROCM_RUNTIME_IMAGE} AS llama-cpp

ARG DEBIAN_FRONTEND=noninteractive
ARG LLAMA_CPP_COMMIT
ARG ROCM_VERSION
ARG MESA_VULKAN_VERSION=26.0.8-1ubuntu0.3
ARG VULKAN_VERSION=1.4.341.0-1
ARG PIP_NO_CACHE_DIR=true
ARG PIP_CACHE_DIR=/var/cache/paracetamol/pip

ENV VIRTUAL_ENV=/opt/venv \
    PATH=/opt/venv/bin:${PATH} \
    PIP_DISABLE_PIP_VERSION_CHECK=1

RUN apt-get update && \
    apt-get install -y --no-install-recommends \
        libcurl4t64 \
        libgomp1 \
        "libvulkan1=${VULKAN_VERSION}" \
        "mesa-vulkan-drivers=${MESA_VULKAN_VERSION}" && \
    rm -rf /var/lib/apt/lists/*

COPY --from=llama-builder /opt/llama-install/ /usr/local/
COPY applications/llama-cpp/entrypoint.sh \
    /usr/local/bin/paracetamol-llama-entrypoint
COPY applications/llama-cpp/model-load-policy.sh \
    /usr/local/share/paracetamol/llama-model-load-policy.sh
RUN chmod 0644 /usr/local/share/paracetamol/llama-model-load-policy.sh
COPY applications/llama-cpp/chat-templates/ \
    /usr/local/share/paracetamol/llama-chat-templates/
RUN chmod 0755 /usr/local/bin/paracetamol-llama-entrypoint && \
    chmod 0444 \
        /usr/local/share/paracetamol/llama-chat-templates/*.jinja && \
    mkdir -p /data && \
    ldconfig

ENV HOME=/data/home \
    XDG_CACHE_HOME=/tmp \
    LLAMA_CACHE=/data/cache

LABEL org.opencontainers.image.title="Paracetamol llama.cpp" \
      org.opencontainers.image.description="Locally built llama.cpp server and CLI for AMD GPUs" \
      org.opencontainers.image.licenses="MIT" \
      org.opencontainers.image.revision="${LLAMA_CPP_COMMIT}" \
      io.github.fff7d1bc.paracetamol.rocm.version="${ROCM_VERSION}" \
      io.github.fff7d1bc.paracetamol.llama-cpp.source-tree="3feef8890541d6aea680114e71b56599841b268d" \
      io.github.fff7d1bc.paracetamol.llama-cpp.patches="hip-apu-host-buffer,quantized-kv-flash-attention,qwen4exp-direct-reader,process-allocation-policy,hip-strix-halo-graph-recapture,hip-strix-halo-tiled-gdn,hip-qwen4exp-qsa-kernels,hip-qwen4exp-pipeline,hip-qwen4exp-graph-optimizations,hip-mmq-activation-sum-compat,topk-moe-boundaries,hip-qwen4exp-decode,qwen4exp-mmq-scheduling,server-speculative-metrics,dflash-mtmd-position-gap" \
      io.github.fff7d1bc.paracetamol.gpu.targets="gfx1150,gfx1151,gfx1200,gfx1201"

WORKDIR /data
EXPOSE 8080
STOPSIGNAL SIGINT
ENTRYPOINT ["/usr/local/bin/paracetamol-llama-entrypoint"]

# Gufo is a native HIP engine that does not use PyTorch. The maintenance
# requirement is XRT for its NPU module; the GPU-only option keeps that module
# and the host XRT lookup out of a build that only exposes /dev/kfd. The image
# is built for gfx1151 only because that is the single target accepted so far;
# the entrypoint rejects every other architecture instead of claiming support.
FROM native-rocm-sdk AS gufo-sdk

ARG DEBIAN_FRONTEND=noninteractive
RUN apt-get update && \
    apt-get install -y --no-install-recommends \
        cargo \
        cmake \
        ninja-build \
        pkg-config \
        rustc \
        libicu-dev \
        libcurl4-openssl-dev \
        libssl-dev \
        libpng-dev \
        libjpeg-dev \
        libwebp-dev \
        libsndfile1-dev \
        libsoxr-dev \
        libavformat-dev \
        libavcodec-dev \
        libavutil-dev \
        libswscale-dev && \
    rm -rf /var/lib/apt/lists/*

FROM gufo-sdk AS gufo-builder

ARG GUFO_SOURCE_COMMIT
ARG GUFO_BUILD_JOBS=12

WORKDIR /opt/gufo
COPY applications/gufo/gufo-gpu-only.patch \
    /opt/paracetamol/gufo-gpu-only.patch
RUN git init . && \
    git remote add origin https://github.com/gufo-org/gufo.git && \
    git fetch --depth=1 origin "${GUFO_SOURCE_COMMIT}" && \
    git checkout --detach FETCH_HEAD && \
    test "$(git rev-parse HEAD)" = "${GUFO_SOURCE_COMMIT}" && \
    git apply /opt/paracetamol/gufo-gpu-only.patch && \
    rocm_root="$(rocm-sdk path --root)" && \
    site_packages="$(python -c 'import sysconfig; print(sysconfig.get_paths()["purelib"])')" && \
    cmake -S . -B build -G Ninja \
        -DCMAKE_BUILD_TYPE=Release \
        -DENGINE_ENABLE_HIP=ON \
        -DCMAKE_HIP_ARCHITECTURES=gfx1151 \
        "-DCMAKE_HIP_COMPILER=${rocm_root}/lib/llvm/bin/clang++" \
        "-DCMAKE_PREFIX_PATH=${rocm_root};$(rocm-sdk path --cmake)" \
        "-DCMAKE_BUILD_RPATH=${rocm_root}/lib" \
        "-DCMAKE_INSTALL_RPATH=${site_packages}/_rocm_sdk_core/lib;${site_packages}/_rocm_sdk_libraries/lib" \
        -DCMAKE_INSTALL_PREFIX=/usr/local \
        -DBUILD_TESTING=OFF \
        -DGUFO_BUILD_TOOLS=OFF \
        -DGUFO_BUILD_NPU_XRT=OFF \
        "-DGUFO_RELEASE_VERSION=$(tr -d '\n' < version.txt)" \
        "-DGUFO_REVISION=${GUFO_SOURCE_COMMIT}" && \
    cmake --build build --parallel "${GUFO_BUILD_JOBS}" --target gufo && \
    DESTDIR=/opt/gufo-install cmake --install build --config Release

FROM ${ROCM_RUNTIME_IMAGE} AS gufo

ARG DEBIAN_FRONTEND=noninteractive
ARG ROCM_VERSION
ARG GUFO_SOURCE_COMMIT

RUN apt-get update && \
    apt-get install -y --no-install-recommends \
        ffmpeg \
        libcurl4t64 \
        libgomp1 \
        libicu78 \
        libjpeg-turbo8 \
        libpng16-16t64 \
        libsndfile1 \
        libsoxr0 \
        libssl3t64 \
        libwebp7 && \
    rm -rf /var/lib/apt/lists/*

COPY --from=gufo-builder /opt/gufo-install/usr/local/ /usr/local/
COPY --chmod=0644 --from=gufo-builder /opt/gufo/LICENSE \
    /usr/local/share/licenses/gufo/LICENSE
COPY applications/gufo/entrypoint.sh \
    /usr/local/bin/paracetamol-gufo-entrypoint
RUN chmod 0755 /usr/local/bin/paracetamol-gufo-entrypoint && \
    mkdir -p /data && \
    ldconfig

ENV HOME=/data/home \
    XDG_CACHE_HOME=/tmp

LABEL org.opencontainers.image.title="Paracetamol Gufo" \
      org.opencontainers.image.description="Locally built Gufo Flash-Next server for gfx1151" \
      org.opencontainers.image.licenses="MIT" \
      org.opencontainers.image.revision="${GUFO_SOURCE_COMMIT}" \
      io.github.fff7d1bc.paracetamol.rocm.version="${ROCM_VERSION}" \
      io.github.fff7d1bc.paracetamol.gufo.patch="gufo-gpu-only" \
      io.github.fff7d1bc.paracetamol.gpu.targets="gfx1151"

WORKDIR /data
EXPOSE 8080
STOPSIGNAL SIGINT
ENTRYPOINT ["/usr/local/bin/paracetamol-gufo-entrypoint"]
