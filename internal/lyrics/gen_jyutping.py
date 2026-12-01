#!/usr/bin/env python3
# 生成 jyutping.txt.gz（jyutping.go 内嵌的粤拼词典）：每个字的常用读音，加上
# 读音和逐字读不一样的词（銀行 ngan4 hong4），繁体、简体两种写法都收。
# 数据来自 rime-cantonese（CC BY 4.0）的 jyut6ping3.chars / words 词典和
# OpenCC（Apache 2.0）的 TSCharacters.txt、STCharacters.txt，见 JYUTPING-NOTICE.md。
#
#   python3 gen_jyutping.py <rime-cantonese 目录> <OpenCC dictionary 目录>
import gzip
import os
import sys


def body(path):
    on = False
    for line in open(path, encoding="utf-8"):
        line = line.rstrip("\n")
        if line == "...":
            on = True
        elif on and line and not line.startswith("#"):
            yield line.split("\t")


def weight(p):
    # 不写百分比的是默认读音
    if len(p) < 3 or not p[2].endswith("%"):
        return 100.0
    try:
        return float(p[2][:-1])
    except ValueError:
        return 100.0


def is_han(c):
    o = ord(c)
    return 0x3400 <= o <= 0x9FFF or 0xF900 <= o <= 0xFAFF or 0x20000 <= o <= 0x3134F


def opencc(path):
    out = {}
    for line in open(path, encoding="utf-8"):
        if line.startswith("#") or "\t" not in line:
            continue
        k, v = line.rstrip("\n").split("\t", 1)
        out[k] = v.split(" ")[0]  # 第一个是默认转换
    return out


def main(rime, opencc_dir):
    t2s = opencc(os.path.join(opencc_dir, "TSCharacters.txt"))
    s2t = opencc(os.path.join(opencc_dir, "STCharacters.txt"))
    simp = lambda w: "".join(t2s.get(c, c) for c in w)

    # 字：取权重最高的读音，同分取先出现的
    chars = {}
    for p in body(os.path.join(rime, "jyut6ping3.chars.dict.yaml")):
        if len(p) < 2 or len(p[0]) != 1 or not is_han(p[0]):
            continue
        w = weight(p)
        if p[0] not in chars or w > chars[p[0]][0]:
            chars[p[0]] = (w, p[1])
    # 简体字读它最常对应的繁体字（种 → 種 zung2，里 → 裏 leoi5）；
    # OpenCC 没有的，本身又不在词典里时，用任一繁体字的读音
    trad = dict(chars)
    for s, t in s2t.items():
        if t != s and t in trad:
            chars[s] = trad[t]
    for c, (w, r) in trad.items():
        s = simp(c)
        if s != c and s not in chars:
            chars[s] = (w - 0.001, r)
    char = {c: r for c, (w, r) in chars.items()}

    words = {}
    for p in body(os.path.join(rime, "jyut6ping3.words.dict.yaml")):
        if len(p) < 2 or len(p[0]) < 2 or not all(is_han(c) for c in p[0]):
            continue
        if len(p[1].split(" ")) != len(p[0]):
            continue
        w = weight(p)
        for k, wk in ((p[0], w), (simp(p[0]), w - 0.001)):
            if k not in words or wk > words[k][0]:
                words[k] = (wk, p[1])

    out = dict(char)
    for k, (w, r) in words.items():
        if " ".join(char.get(c, "") for c in k) != r:
            out[k] = r
    data = "".join(f"{k}\t{out[k]}\n" for k in sorted(out)).encode("utf-8")
    dst = os.path.join(os.path.dirname(os.path.abspath(__file__)), "jyutping.txt.gz")
    with open(dst, "wb") as f:
        f.write(gzip.compress(data, 9, mtime=0))
    n = sum(1 for k in out if len(k) > 1)
    print(f"{len(char)} chars, {n} words, {os.path.getsize(dst)} bytes")


if __name__ == "__main__":
    main(sys.argv[1], sys.argv[2])
