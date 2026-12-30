#!/bin/bash
# Build llama.cpp's server (MIT license) as static programs for ordinary 64-bit
# computers: v2 for processors from about 2009 on (SSE4.2), v3 for those from
# about 2013 on (AVX2). Older ones need another C library. Needs cmake, ninja and the Android NDK, whose compiler
# also makes programs that run on any x86-64 kernel.
#   NDK=/path/to/ndk tools/build-llama-pc.sh
# Makes out/llama-pc-v2 and out/llama-pc-v3, and out/part-pc-v2 and out/part-pc-v3: the
# program that calculates a part of a model for another computer, see docs/pool.md. Both
# speak to each other through a file socket, which is what the patch is for.
set -euo pipefail
cd "$(dirname "$0")/.."
v=v1.2.0; sum=37b7738ab4410424bc0534720c39b9cfd0157f2ee99f971b2428f512c386f895
b=build/llama; mkdir -p $b out
[ -s $b/src.tar.gz ] || curl -fL -o $b/src.tar.gz "https://github.com/ggml-org/llama.cpp/archive/refs/tags/$v.tar.gz"
echo "$sum  $b/src.tar.gz" | shasum -a 256 -c -
[ -d $b/src ] || { mkdir $b/src && tar -xzf $b/src.tar.gz -C $b/src --strip-components 1; }
grep -q is_path $b/src/ggml/src/ggml-rpc/transport.cpp || patch -d $b/src -p1 <tools/patches/llama-rpc-unix.patch
one() { # NAME PROCESSOR WHAT-IT-HAS
    cmake -G Ninja -S $b/src -B $b/pc-"$1" -DCMAKE_BUILD_TYPE=Release -DCMAKE_TOOLCHAIN_FILE="$NDK/build/cmake/android.toolchain.cmake" \
        -DANDROID_ABI=x86_64 -DANDROID_PLATFORM=android-35 -DANDROID_STL=c++_static -DCMAKE_C_FLAGS="-march=$2" -DCMAKE_CXX_FLAGS="-march=$2" \
        -DGGML_NATIVE=OFF -DGGML_SSE42=ON -DGGML_AVX="$3" -DGGML_AVX2="$3" -DGGML_FMA="$3" -DGGML_F16C="$3" -DGGML_BMI2="$3" \
        -DBUILD_SHARED_LIBS=OFF -DCMAKE_EXE_LINKER_FLAGS=-static -DGGML_OPENMP=OFF -DGGML_RPC=ON -DLLAMA_OPENSSL=OFF -DLLAMA_BUILD_TESTS=OFF \
        -DLLAMA_BUILD_EXAMPLES=OFF >$b/pc-"$1".cmake.log
    ninja -j "${CPUS:-3}" -C $b/pc-"$1" llama-server ggml-rpc-server >$b/pc-"$1".log || { grep -E "error|FAILED" $b/pc-"$1".log | head -20; return 1; }
    strip=$(ls "$NDK"/toolchains/llvm/prebuilt/*/bin/llvm-strip)
    "$strip" -o out/llama-pc-"$1" $b/pc-"$1"/bin/llama-server
    "$strip" -o out/part-pc-"$1" $b/pc-"$1"/bin/ggml-rpc-server
}
one v2 x86-64-v2 OFF
one v3 x86-64-v3 ON
ls -l out/llama-pc-* out/part-pc-*
