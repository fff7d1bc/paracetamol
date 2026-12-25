# docker.io/library/ubuntu:resolute-20261203 (26.04), multi-architecture index resolved 2026-12-03.
ARG ROCM_RUNTIME_IMAGE=localhost/paracetamol:runtime-ubuntu26.04-rocm10.2-r2
ARG UBUNTU_IMAGE=docker.io/library/ubuntu@sha256:a8417def3fc37c2d8cf513fe69ef871d415a45a27847779fae461c5047710edd
ARG ROCM_PACKAGE_INDEX=https://stable.repo.amd.com/rocm/whl-next/
ARG ROCM_VERSION=10.2.0
ARG LLAMA_CPP_COMMIT=38eff1303a14f3a2e8fd0f8a3258622b5d633299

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
    PIP_DISABLE_PIP_VERSION_CHECK=1 \
    PYTHONDONTWRITEBYTECODE=1

COPY containers/rocm-runtime.requirements.txt /opt/paracetamol/rocm-runtime.requirements.txt

RUN test "$(grep -c "^rocm==${ROCM_VERSION} --hash=sha256:" /opt/paracetamol/rocm-runtime.requirements.txt)" = 1 && \
    apt-get update && \
    apt-get install -y --no-install-recommends \
        ca-certificates \
        libatomic1 \
        libnuma1 \
        python3 \
        python3-venv && \
    rm -rf /var/lib/apt/lists/* && \
    python3 -m venv "${VIRTUAL_ENV}" && \
    python -m pip install --no-compile \
        --require-hashes \
        --index-url "${ROCM_PACKAGE_INDEX}" \
        --requirement /opt/paracetamol/rocm-runtime.requirements.txt && \
    python -m pip check && \
    find "${VIRTUAL_ENV}" -type d -name __pycache__ -prune -exec rm -rf {} +

LABEL org.opencontainers.image.title="Paracetamol ROCm runtime" \
      org.opencontainers.image.description="Shared minimal ROCm runtime for locally built Paracetamol images" \
      io.github.fff7d1bc.paracetamol.rocm.version="${ROCM_VERSION}" \
      io.github.fff7d1bc.paracetamol.gpu.targets="gfx1150,gfx1151,gfx1200,gfx1201"

FROM ${ROCM_RUNTIME_IMAGE} AS native-rocm-sdk

ARG DEBIAN_FRONTEND=noninteractive
ARG ROCM_VERSION
ARG ROCM_PACKAGE_INDEX
ARG PIP_NO_CACHE_DIR=true
ARG PIP_CACHE_DIR=/var/cache/paracetamol/pip

ENV VIRTUAL_ENV=/opt/venv \
    PATH=/opt/venv/bin:${PATH} \
    PIP_DISABLE_PIP_VERSION_CHECK=1 \
    PYTHONDONTWRITEBYTECODE=1

COPY containers/rocm-devel.requirements.txt /opt/paracetamol/rocm-devel.requirements.txt

RUN test "$(grep -c "^rocm==${ROCM_VERSION} --hash=sha256:" /opt/paracetamol/rocm-devel.requirements.txt)" = 1 && \
    apt-get update && \
    apt-get install -y --no-install-recommends \
        build-essential \
        git \
        python3-pip && \
    git config --system init.defaultBranch main && \
    rm -rf /var/lib/apt/lists/* && \
    python -m pip install --no-compile \
        --require-hashes \
        --index-url "${ROCM_PACKAGE_INDEX}" \
        --requirement /opt/paracetamol/rocm-devel.requirements.txt && \
    python -m pip check && \
    rocm-sdk init && \
    test -x "$(rocm-sdk path --bin)/hipcc" && \
    test -d "$(rocm-sdk path --cmake)" && \
    find "${VIRTUAL_ENV}" -type d -name __pycache__ -prune -exec rm -rf {} +

FROM native-rocm-sdk AS llama-rocm-sdk

ARG DEBIAN_FRONTEND=noninteractive
ARG VULKAN_VERSION=1.4.341.0-1

RUN apt-get update && \
    apt-get install -y --no-install-recommends \
        cmake \
        curl \
        libcurl4-openssl-dev \
        libomp-dev \
        "libvulkan-dev=${VULKAN_VERSION}" \
        ninja-build && \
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
COPY applications/llama-cpp/topk-moe-boundaries.patch \
    /opt/paracetamol/llama-topk-moe-boundaries.patch
COPY applications/llama-cpp/hip-qwen4exp-decode.patch \
    /opt/paracetamol/llama-hip-qwen4exp-decode.patch
COPY applications/llama-cpp/qwen4exp-mmq-scheduling.patch \
    /opt/paracetamol/llama-qwen4exp-mmq-scheduling.patch
COPY applications/llama-cpp/recurrent-moved-cell-snapshots.patch \
    /opt/paracetamol/llama-recurrent-moved-cell-snapshots.patch
COPY applications/llama-cpp/process-allocation-policy.patch \
    /opt/paracetamol/llama-process-allocation-policy.patch
RUN git init . && \
    git remote add origin https://github.com/ggml-org/llama.cpp.git && \
    git fetch --depth=1 origin "${LLAMA_CPP_COMMIT}" && \
    git checkout --detach FETCH_HEAD && \
    test "$(git rev-parse HEAD)" = "${LLAMA_CPP_COMMIT}" && \
    git submodule update --init --recursive --depth=1 && \
    printf '%s\n' '9ed79e2ad7641ce14a949ce0c6ec33bc7ec16ed32f05922dfa7dad5d5e926e36  ggml/src/ggml-vulkan/cmake/shaderc/sources.json' | \
        sha256sum --check --strict - && \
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
    git apply --check /opt/paracetamol/llama-topk-moe-boundaries.patch && \
    git apply /opt/paracetamol/llama-topk-moe-boundaries.patch && \
    git apply --check /opt/paracetamol/llama-hip-qwen4exp-decode.patch && \
    git apply /opt/paracetamol/llama-hip-qwen4exp-decode.patch && \
    git apply --check /opt/paracetamol/llama-qwen4exp-mmq-scheduling.patch && \
    git apply /opt/paracetamol/llama-qwen4exp-mmq-scheduling.patch && \
    git apply --check /opt/paracetamol/llama-recurrent-moved-cell-snapshots.patch && \
    git apply /opt/paracetamol/llama-recurrent-moved-cell-snapshots.patch && \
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
    cp LICENSE licenses/LICENSE-shaderc /opt/llama-install/share/licenses/paracetamol/llama-cpp/ && \
    cp vendor/wuffs/LICENSE /opt/llama-install/share/licenses/paracetamol/llama-cpp/LICENSE-wuffs

COPY applications/llama-cpp/test-native-policy.cpp /opt/paracetamol/test-llama-native-policy.cpp
RUN c++ -O2 -std=c++17 -Icommon -Isrc -Iinclude -Iggml/include -Ivendor \
        /opt/paracetamol/test-llama-native-policy.cpp \
        -L/opt/llama-install/lib -Wl,-rpath,/opt/llama-install/lib \
        -lllama-common -lllama -lggml -lggml-base -pthread \
        -o /tmp/test-llama-native-policy && \
    LD_LIBRARY_PATH=/opt/llama-install/lib /tmp/test-llama-native-policy

# Render the reviewed templates through the pinned Jinja engine. The fixture
# also proves a hostile template's hidden directive is reviewable text, not
# executable code.
COPY applications/llama-cpp/chat-templates/ /opt/paracetamol/chat-templates/
COPY applications/llama-cpp/test-chat-template-policy.cpp \
    applications/llama-cpp/build-chat-template-policy-test.sh /opt/paracetamol/
RUN bash /opt/paracetamol/build-chat-template-policy-test.sh \
        /opt/llama.cpp /opt/llama-install/lib /tmp/chat-template-policy-test && \
    LD_LIBRARY_PATH=/opt/llama-install/lib \
        /tmp/chat-template-policy-test/test-chat-template-policy /opt/paracetamol/chat-templates

# CPU checks the rollback-state oracle. Hardware acceptance also requires the
# allocated ROCm matcher and observed kernels, not numerical fallback alone.
COPY applications/llama-cpp/test-qwen4exp-conv-rollback.cpp \
    applications/llama-cpp/build-conv-rollback-test.sh /opt/paracetamol/
RUN bash /opt/paracetamol/build-conv-rollback-test.sh \
        /opt/llama.cpp /opt/llama-install/lib /tmp/conv-rollback-test && \
    LD_LIBRARY_PATH=/opt/llama-install/lib \
        /tmp/conv-rollback-test/test-qwen4exp-conv-rollback --cpu

# Both server changes share one rebuild after the native checks. Set the tool
# hint default before argument parsing so explicit client choices still work.
COPY applications/llama-cpp/server-tool-hints.patch \
    /opt/paracetamol/llama-server-tool-hints.patch
COPY applications/llama-cpp/server-speculative-metrics.patch \
    /opt/paracetamol/llama-server-speculative-metrics.patch
COPY applications/llama-cpp/test-server-speculative-metrics.cpp \
    /opt/paracetamol/test-server-speculative-metrics.cpp
RUN printf '%s\n' \
        '5a85cff415f6faec8f0ca2a82a12807365e0915e626099b2bdff3837f1694fde  /opt/paracetamol/llama-server-tool-hints.patch' \
        | sha256sum --check --strict - && \
    git apply --check /opt/paracetamol/llama-server-tool-hints.patch && \
    git apply /opt/paracetamol/llama-server-tool-hints.patch && \
    git apply --check /opt/paracetamol/llama-server-speculative-metrics.patch && \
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
        '7d7bd8bde63d0b52b1dcc0647a369542749dfe087d75f1f2f1469d1af99c789f  /opt/paracetamol/llama-dflash-mtmd-position-gap.patch' \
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
    test "$(git write-tree)" = b9c7e8537bc41f2a2f2d8a46893554ebf4b1bcd5


FROM ${ROCM_RUNTIME_IMAGE} AS llama-cpp

ARG DEBIAN_FRONTEND=noninteractive
ARG LLAMA_CPP_COMMIT
ARG ROCM_VERSION
ARG MESA_VULKAN_VERSION=26.2.4-1ubuntu1~26.04.1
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
        /usr/local/share/paracetamol/llama-chat-templates/*.jinja \
        /usr/local/share/paracetamol/llama-chat-templates/SHA256SUMS && \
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
      io.github.fff7d1bc.paracetamol.llama-cpp.source-tree="b9c7e8537bc41f2a2f2d8a46893554ebf4b1bcd5" \
      io.github.fff7d1bc.paracetamol.llama-cpp.patches="hip-apu-host-buffer,quantized-kv-flash-attention,qwen4exp-direct-reader,process-allocation-policy,hip-strix-halo-graph-recapture,hip-strix-halo-tiled-gdn,hip-qwen4exp-qsa-kernels,hip-qwen4exp-pipeline,hip-qwen4exp-graph-optimizations,topk-moe-boundaries,hip-qwen4exp-decode,qwen4exp-mmq-scheduling,recurrent-moved-cell-snapshots,server-tool-hints,server-speculative-metrics,dflash-mtmd-position-gap" \
      io.github.fff7d1bc.paracetamol.gpu.targets="gfx1150,gfx1151,gfx1200,gfx1201"

WORKDIR /data
EXPOSE 8080
STOPSIGNAL SIGINT
ENTRYPOINT ["/usr/local/bin/paracetamol-llama-entrypoint"]
