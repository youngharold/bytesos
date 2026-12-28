#!/bin/bash
# Build llama.cpp's server (MIT license) as one static program for small arm64
# devices without the newer instructions. Needs Docker. Makes out/llama-server.
set -euo pipefail
cd "$(dirname "$0")/.."
v=v1.2.0; sum=37b7738ab4410424bc0534720c39b9cfd0157f2ee99f971b2428f512c386f895
b=build/llama; mkdir -p $b out
[ -s $b/src.tar.gz ] || curl -fL -o $b/src.tar.gz "https://github.com/ggml-org/llama.cpp/archive/refs/tags/$v.tar.gz"
echo "$sum  $b/src.tar.gz" | shasum -a 256 -c -
[ -d $b/src ] || { mkdir $b/src && tar -xzf $b/src.tar.gz -C $b/src --strip-components 1; }
docker build -q -t bytesos-llama:1 - <<'DOCKER'
FROM debian:13-slim
RUN apt-get update -qq && apt-get install -y -qq --no-install-recommends g++ cmake ninja-build >/dev/null
DOCKER
docker run --rm --network none --platform linux/arm64 --cpus "${CPUS:-3}" -v "$PWD/$b:/l" bytesos-llama:1 sh -c '
    cd /l && cmake -G Ninja -S src -B b -DCMAKE_BUILD_TYPE=Release -DGGML_NATIVE=OFF -DGGML_CPU_ARM_ARCH=armv8-a+crc \
        -DCMAKE_C_FLAGS=-mtune=cortex-a53 -DCMAKE_CXX_FLAGS=-mtune=cortex-a53 -DBUILD_SHARED_LIBS=OFF -DCMAKE_EXE_LINKER_FLAGS=-static \
        -DGGML_OPENMP=OFF -DLLAMA_OPENSSL=OFF -DLLAMA_BUILD_TESTS=OFF -DLLAMA_BUILD_EXAMPLES=OFF >cmake.log &&
    ninja -C b llama-server >build.log && strip -o llama-server b/bin/llama-server'
cp $b/llama-server out/llama-server; ls -la out/llama-server
