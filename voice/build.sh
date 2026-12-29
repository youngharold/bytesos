#!/bin/sh
# Builds hear with its models, and pair, for 64-bit ARM Linux. The result is out/voice.
# Needs Docker on a 64-bit ARM computer and Go 1.25 or newer, or a folder with it in GOROOT.
# Everything it fetches is checked against a sum in this file. CPUS: how many processors it may use (3).
# The first time takes about ten minutes and 700 MB, most of it for ONNX Runtime. After that, seconds.
set -eu
CPUS="${CPUS:-3}"

if [ "${1:-}" != inside ]; then
    cd "$(dirname "$0")/.."
    mkdir -p build/voice out/voice
    [ -n "${GOROOT:-}" ] && PATH="$GOROOT/bin:$PATH"
    export GOTOOLCHAIN=local GOPROXY=off GOMAXPROCS="$CPUS"
    ( cd voice/pair
      [ -z "$(gofmt -l .)" ] || { echo "not formatted: $(gofmt -l .)"; exit 1; }
      go vet ./...
      go test -count=1 ./...
      CGO_ENABLED=0 GOOS=linux GOARCH=arm64 go build -trimpath -ldflags="-s -w" -o ../../out/voice/pair . )
    docker build -q -t bytesos-voice:1 - >/dev/null <<'IMAGE'
FROM debian:trixie-slim
RUN apt-get update && apt-get install -y --no-install-recommends g++ cmake ninja-build python3 python3-pip git patch curl ca-certificates xz-utils unzip
IMAGE
    exec docker run --rm --cpus "$CPUS" -e CPUS="$CPUS" -v "$PWD:/work" bytesos-voice:1 nice /work/voice/build.sh inside
fi

cd /work/build/voice
export PYTHONPATH="$PWD/python"
ORT=onnxruntime-1.32.0
SPEED=https://huggingface.co/SpeedAudio261119/SpeedASR-v1-65M/resolve/276f8857aecf2667740567c73c83d681501eb534

fetch() { # FILE SUM ADDRESS
    [ -s "$1" ] || { mkdir -p "$(dirname "$1")"; curl -fsSL --retry 3 -o "$1.part" "$3"; mv "$1.part" "$1"; }
    echo "$2  $1" | sha256sum -c --quiet || { echo "$1 is not what it was"; exit 1; }
}
fetch ort.tar.gz 8bb6dde72d89509b8c014a440bf113505d86af99e8f143da3de1a3feb8132561 "https://github.com/microsoft/onnxruntime/archive/refs/tags/v1.32.0.tar.gz"
fetch speed/encoder-epoch-99-avg-1.onnx 768fedad168901e872e46477b347adc95cc304ed9ee60ee57c95b60916da42f0 "$SPEED/onnx/encoder-epoch-99-avg-1.onnx"
fetch speed/decoder-epoch-99-avg-1.onnx 1fc497358cc2f63d4dcd3f249da1e4f29a04315c5d7e4aa358cfaf17ea8d5db1 "$SPEED/onnx/decoder-epoch-99-avg-1.onnx"
fetch speed/joiner-epoch-99-avg-1.onnx c26540ac6d9ac00191436193bc22a8dd3ceae7bd3a83058aa2d18e1470bed5f4 "$SPEED/onnx/joiner-epoch-99-avg-1.onnx"
fetch speed/tokens.txt a238b7a0fa67aa6be998ca13dd129d69c50639970583e32232dd149e5448210a "$SPEED/tokens.txt"
fetch speed/LICENSE cfc7749b96f63bd31c3c42b5c471bf756814053e847c10f3eb003417bc523d30 "$SPEED/LICENSE"
fetch silero/silero_vad.onnx f6f4407b41e05e277e7f5cfd9b9ae957b1dfe763c6076a934734c0b448e09b31 "https://raw.githubusercontent.com/snakers4/silero-vad/57053ec6ef95ab4704d380e3ff5b98c2f093586c/src/silero_vad/data/silero_vad.onnx"
fetch silero/LICENSE 2e63e9a38b6e8fc0c7bc37ce174caca1862870856c6daf5697cfb785e925520b "https://raw.githubusercontent.com/snakers4/silero-vad/57053ec6ef95ab4704d380e3ff5b98c2f093586c/LICENSE"

[ -e python/.done ] || { pip install -q --no-deps --only-binary :all: --require-hashes --root-user-action ignore --target python -r /work/voice/packages.txt; touch python/.done; }
[ -d "$ORT" ] || { rm -rf unpack; mkdir unpack; tar xzf ort.tar.gz -C unpack; mv "unpack/$ORT" .; rmdir unpack; }
[ -e model/speech.ort ] || python3 /work/voice/models.py speed silero/silero_vad.onnx model
cp speed/tokens.txt model/

# Only the operations these models need, no reading of other models, no reports about use to anybody.
if [ ! -e ort/.done ]; then
    python3 $ORT/tools/python/create_reduced_build_config.py --format ORT --enable_type_reduction model needed.config
    python3 $ORT/tools/ci_build/build.py --build_dir ort --config MinSizeRel --minimal_build --no_telemetry \
        --include_ops_by_config needed.config --enable_reduced_operator_type_support --disable_ml_ops --no_kleidiai \
        --skip_tests --skip_submodule_sync --compile_no_warning_as_error --allow_running_as_root \
        --parallel "$CPUS" --cmake_generator Ninja --cmake_extra_defines onnxruntime_BUILD_UNIT_TESTS=OFF >ort.log 2>&1 ||
        { tail -20 ort.log; exit 1; }
    touch ort/.done
fi

OUT=/work/out/voice
mkdir -p $OUT/model $OUT/licenses
# shellcheck disable=SC2046
g++ -O2 -std=c++17 -Wall -Wextra -static -s -ffunction-sections -isystem $ORT/include/onnxruntime/core/session \
    /work/voice/hear/hear.cc -o $OUT/hear -Wl,--gc-sections -Wl,--start-group $(find ort/MinSizeRel -name '*.a') -Wl,--end-group -lpthread -ldl -lm
cp model/*.ort model/tokens.txt /work/voice/words.txt $OUT/model/
cp $ORT/LICENSE $OUT/licenses/onnxruntime
cp $ORT/ThirdPartyNotices.txt $OUT/licenses/onnxruntime-parts
cp speed/LICENSE $OUT/licenses/speedasr
cp silero/LICENSE $OUT/licenses/silero-vad
ls -l $OUT/hear $OUT/pair $OUT/model
/work/voice/test/test.sh $OUT
