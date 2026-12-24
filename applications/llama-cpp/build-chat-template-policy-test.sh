#!/usr/bin/env bash
# Compile only; the caller runs the fixture with the reviewed template directory.
set -euo pipefail
[[ $# == 3 ]] || { echo 'usage: build-chat-template-policy-test.sh SOURCE LIBRARY_DIR OUTPUT_DIR' >&2; exit 2; }
script_dir=$(cd -- "$(dirname -- "$0")" && pwd)
source_dir=$(cd -- "$1" && pwd)
library_dir=$(cd -- "$2" && pwd)
mkdir -p -- "$3"
output_dir=$(cd -- "$3" && pwd)
# The fixture depends on the pinned chat-template API and its input marking.
test "$(git -C "$source_dir" rev-parse HEAD)" = 38eff1303a14f3a2e8fd0f8a3258622b5d633299
"${CXX:-c++}" -std=c++17 -O2 -Wall -Wextra -Werror -Wno-unused-function \
    -DGGML_SHARED -DGGML_BACKEND_SHARED \
    -I "$source_dir/common" -I "$source_dir" -I "$source_dir/include" \
    -I "$source_dir/ggml/include" \
    "$script_dir/test-chat-template-policy.cpp" -L "$library_dir" \
    "-Wl,-rpath-link,$library_dir" '-Wl,-rpath,$ORIGIN/../lib:/usr/local/lib' \
    -lllama-common -lllama -lggml -lggml-base -pthread -ldl \
    -o "$output_dir/test-chat-template-policy"
# Run with the reviewed templates:
# LD_LIBRARY_PATH=LIBRARY_DIR OUTPUT_DIR/test-chat-template-policy TEMPLATE_DIR
