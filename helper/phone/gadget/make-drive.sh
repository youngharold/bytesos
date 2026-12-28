#!/bin/bash
# Make the small drive that the phone shows to a computer: out/helper/helper.img
# with the helper for both kinds of processor, and helper.sha256. Both belong into
# /data/plug on the phone. The same files give the same drive. After build.sh;
# needs Docker with an image that has mkfs.fat and mtools.
set -eu
cd "$(dirname "$0")/../../../out/helper"
grep "helper-.*exe" SHA256SUMS | { command -v sha256sum >/dev/null && sha256sum -c - || shasum -a 256 -c -; }
docker run --rm -i --network none -v "$PWD:/o" "${IMAGE:-bytesos-plug:1}" bash -euc '
    w=$(mktemp -d); export SOURCE_DATE_EPOCH=1767225600 TZ=UTC MTOOLS_SKIP_CHECK=1
    cp /o/helper-amd64.exe /o/helper-arm64.exe "$w/"
    sed "s/\$/\r/" >"$w/README.txt" <<TXT
BytesOS, the helper

Start helper-amd64. If this computer has an ARM processor, start helper-arm64.
Windows asks whether it may make changes. Then six digits are shown here and on
the phone. Compare them.

It looks at this computer, and it repairs only what somebody agrees to on the
phone. When it ends, nothing of it stays here.

Use it only on computers that belong to you, or whose owner has asked you. If
Windows does not let it start, leave it at that.

https://bytesos.org
TXT
    touch -d @$SOURCE_DATE_EPOCH "$w"/*
    # A partition, because Windows shows some drives without one as damaged
    truncate -s 40M "$w/part"
    mkfs.fat --invariant -F 16 -n BYTESOS -i 48454c50 -h 2048 "$w/part" >/dev/null
    for f in README.txt helper-amd64.exe helper-arm64.exe; do mcopy -m -i "$w/part" "$w/$f" ::/; mattrib +r -i "$w/part" "::/$f"; done
    python3 - "$w/part" /o/helper.img <<PY
import struct, sys
part = open(sys.argv[1], "rb").read(); n = len(part) // 512
b = bytearray(2048 * 512); b[0x1b8:0x1bc] = b"BYTH"
b[0x1be:0x1ce] = struct.pack("<B3sB3sII", 0, bytes([254, 255, 255]), 0x0e, bytes([254, 255, 255]), 2048, n)
b[510:512] = bytes([0x55, 0xaa])
open(sys.argv[2], "wb").write(b + part)
PY
    fsck.fat -n "$w/part" >/dev/null
    for f in helper-amd64.exe helper-arm64.exe; do mcopy -i "/o/helper.img@@1M" "::/$f" "$w/back"; cmp "$w/back" "/o/$f"; rm "$w/back"; done
    cd /o; sha256sum helper.img | tee helper.sha256'
ls -l helper.img
