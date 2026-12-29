#!/bin/bash
# An image for a USB stick, for old computers without the phone. out/plug.img is one
# already, as it is: then everything is set up at the keyboard of the computer. This
# script puts more on it.
#   tools/make-stick.sh NAME|- STICK.IMG [WIFI] [MODEL.gguf]
# NAME is what out/reach name says. The computer then opens its door on its own network
# cable to this one home, and stays silent to everybody else. Without one it is a "-".
# WIFI is a file from out/reach wifi-file, for a computer without a network cable.
# Whoever has such a stick can use that Wi-Fi.
# MODEL.gguf is a small AI model. The computer can then answer questions without the
# internet and without another computer. Its programs come from tools/build-llama-pc.sh.
set -eu
cd "$(dirname "$0")/.."
usage() { sed -n '2,12s/^# *//p' "$0"; exit 2; }
[ $# -ge 2 ] && [ $# -le 4 ] && [[ "$1" =~ ^([A-Za-z0-9_-]{43}|-)$ ]] || usage
name=$1; to=$2; shift 2; wifi=; model=
for x in "$@"; do case "$x" in *.gguf) model=$x ;; *) wifi=$x ;; esac; [ -f "$x" ] || { echo "there is no $x"; exit 1; }; done
f=$(mktemp -d "$(cd "$(dirname "$to")" && pwd)/stick.XXXXXX"); trap 'rm -rf "${f:?}"' EXIT
cp "${PLUG:-out/plug.img}" "$f/stick.img"
[ "$name" = - ] || echo "set whose=plug.home=$name" >"$f/home.cfg"
[ -z "$wifi" ] || cp "$wifi" "$f/wifi.cpio"
if [ -n "$model" ]; then
    # Behind the partition: a list, then the files as plain bytes, see plug/brain.go
    python3 - "$f" "model=$model" "v2=${PROGRAMS:-out}/llama-pc-v2" "v3=${PROGRAMS:-out}/llama-pc-v3" <<'PY'
import hashlib, json, os, struct, sys
f, MB, room, files = sys.argv[1], 1 << 20, 64 << 10, [a.split("=", 1) for a in sys.argv[2:]]
with open(f + "/stick.img", "r+b") as o:
    start, sectors = struct.unpack("<II", o.read(512)[454:462])
    here = ((start + sectors) * 512 + MB - 1) // MB * MB; at = here + MB; parts = {}
    for name, path in files:
        h, n = hashlib.sha256(), 0; o.seek(at)
        with open(path, "rb") as i:
            while b := i.read(MB): h.update(b); n += o.write(b)
        parts[name] = {"at": at, "size": n, "sum": h.hexdigest()}; at = (at + n + MB - 1) // MB * MB
    j = json.dumps(parts).encode(); b = struct.pack("<I", len(j)) + j; b += bytes(room - len(b))
    o.seek(here); o.write(b); o.truncate(at)
open(f + "/ai.cfg", "w").write(f"set ai=plug.ai={max(1, parts['model']['size'] // MB)}:{hashlib.sha256(b).hexdigest()}\n")
PY
fi
docker run --rm --network none --pull never -v "$f:/f" "${PLUG_BUILDER:-bytesos-plug:1}" sh -c 'cd /f && for x in home.cfg wifi.cpio ai.cfg; do if [ -f $x ]; then mcopy -i stick.img@@1M $x ::/; fi; done'
mv "$f/stick.img" "$to"; ls -l "$to"
