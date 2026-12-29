#!/bin/bash
# SPDX-License-Identifier: GPL-2.0-only
# test.sh   check and translation against a slow and simple version of the same, on the
# processor of this computer, and the rights of programs on an imagined machine. Four tests at
# a time, less than a minute. Needs a Mac with
# Docker: the ARM part runs in the container, the x86 part in the Mac's own translator.
set -u; cd "$(dirname "$0")"; t=$(mktemp -d); trap 'rm -rf "$t"' EXIT; n=${1:-20000}
docker run --rm --network none -v "$PWD:/w:ro" -v "$t:/t" "${BUILDER:-second-shift-builder:1}" gcc -O2 -Wall -Wextra -Werror -o /t/arm /w/test.c /w/check.c /w/translate-arm64.c || exit 1
printf '#pragma once\nstruct frame { u64 r[13], word, reached; };\n' >"$t/frame.h"
clang -O1 -fsanitize=address,undefined -Wall -Wextra -I"$t" -o "$t/rights" test-run.c run.c card.c check.c || exit 1
clang -arch x86_64 -O2 -Wall -o "$t/x86" test.c check.c translate-x86-64.c || exit 1
docker run --rm --network none -v "$t:/t" "${BUILDER:-second-shift-builder:1}" nice /t/arm "$n" 11 >"$t/1" 2>&1 & a=$!
nice "$t/x86" "$n" 12 >"$t/2" 2>&1 & b=$!
nice "$t/x86" "$n" 13 >"$t/3" 2>&1 & c=$!
nice "$t/rights" >"$t/4" 2>&1 & d=$!
bad=0; for p in $a $b $c $d; do wait $p || bad=1; done
for i in 1 2 3 4; do head -40 "$t/$i"; done; [ $bad = 0 ] && echo "all good" || { echo "SOMETHING IS WRONG"; exit 1; }
