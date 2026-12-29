#!/usr/bin/env python3
# SPDX-License-Identifier: MIT
"""Counts wrong words: score.py SETS RESULT...

SETS/NAME/list.tsv has lines "key <tab> anything <tab> right text <tab> anything <tab> text with *key words*".
A RESULT is a file of lines "NAME <tab> key <tab> text that was heard". With -v first, it lists missed key words.
Capitals, commas and ways to write the same thing (F12, F twelve) do not count as wrong."""
import collections
import os
import re
import sys

ONES = ("zero one two three four five six seven eight nine ten eleven twelve thirteen fourteen fifteen "
        "sixteen seventeen eighteen nineteen").split()
TENS = "- - twenty thirty forty fifty sixty seventy eighty ninety".split()
SAME = {"mr": "mister", "mrs": "missus", "dr": "doctor", "okay": "ok", "anymore": "any more", "wifi": "wi fi",
        "um": "", "uh": "", "eh": "", "hmm": "", "mm": "", "er": "", "ctrl": "control", "esc": "escape",
        "colour": "color", "colours": "colors", "favour": "favor", "honour": "honor", "neighbour": "neighbor",
        "programme": "program", "programmes": "programs", "labour": "labor", "centre": "center", "grey": "gray",
        "towards": "toward", "cannot": "can not", "gonna": "going to"}


def number(n):
    n = int(n)
    if n < 20:
        return ONES[n]
    if n < 100:
        return TENS[n // 10] + (" " + ONES[n % 10] if n % 10 else "")
    if n < 1000:
        return ONES[n // 100] + " hundred" + (" " + number(n % 100) if n % 100 else "")
    if 1100 <= n < 2000 or 2010 <= n < 2100:  # read as a year
        rest = n % 100
        return number(n // 100) + " " + (number(rest) if rest >= 10 else "o " + number(rest) if rest else "hundred")
    if n < 1000000:
        return number(n // 1000) + " thousand" + (" " + number(n % 1000) if n % 1000 else "")
    return " ".join(ONES[int(c)] for c in str(n))


def words(text):
    t = re.sub(r"<[^ >]*>|\([^)]*\)|\[[^\]]*\]", " ", text).lower().replace("’", "'").replace("%", " percent ")
    t = re.sub(r"(\d),(\d{3})", r"\1\2", t)
    t = re.sub(r"(\d+)(st|nd|rd|th)\b", r"\1", t)
    t = re.sub(r"\d+", lambda m: " " + number(m[0]) + " ", t)
    t = re.sub(r"[^a-z' ]+", " ", t)
    t = re.sub(r"n't\b", " not", t).replace("wo not", "will not").replace("ca not", "can not")
    t = re.sub(r"'(s|re|ve|ll|m|d)\b", r" \1", t).replace("'", " ")
    out = " ".join(SAME.get(w, re.sub(r"(?<=[a-z]{3})is(e|ed|es|ing|ation|ations)$", r"iz\1", w)) for w in t.split())
    return re.sub(r"\b([a-z]) (?=[a-z]\b)", r"\1", out).split()  # "u s b" is "usb"


def errors(right, heard):
    row = list(range(len(heard) + 1))
    for i, x in enumerate(right, 1):
        before, row[0] = row[0], i
        for j, y in enumerate(heard, 1):
            before, row[j] = row[j], min(row[j] + 1, row[j - 1] + 1, before + (x != y))
    return row[-1]


def main():
    args = sys.argv[1:]
    tell = args[:1] == ["-v"]
    root, *files = args[tell:]
    right, stars = {}, {}
    for name in os.listdir(root):
        if os.path.exists(f"{root}/{name}/list.tsv"):
            for line in open(f"{root}/{name}/list.tsv", encoding="utf-8"):
                f = line.rstrip("\n").split("\t")
                right[name, f[0]] = words(f[2])
                stars[name, f[0]] = [words(x) for x in re.findall(r"\*([^*]+)\*", f[4])] if len(f) > 4 else []
    for file in files:
        wrong, total, found, asked, missed = (collections.Counter() for _ in range(5))
        for line in open(file, encoding="utf-8"):
            f = line.rstrip("\n").split("\t")
            if len(f) < 3 or (f[0], f[1]) not in right:
                continue
            key, heard = (f[0], f[1]), words(f[2])
            wrong[f[0]] += errors(right[key], heard)
            total[f[0]] += len(right[key])
            for w in stars[key]:
                there = f" {' '.join(w)} " in f" {' '.join(heard)} "
                found[f[0]] += there
                asked[f[0]] += 1
                missed[" ".join(w)] += not there
        print(f"{os.path.basename(file):26}", " ".join(f"{s} {100 * wrong[s] / total[s]:.1f}" for s in sorted(total)),
              "| key words", " ".join(f"{s} {100 * found[s] / asked[s]:.0f}%" for s in sorted(asked)))
        if tell:
            print("   missed:", dict((w, n) for w, n in missed.most_common(12) if n))


if __name__ == "__main__":
    main()
