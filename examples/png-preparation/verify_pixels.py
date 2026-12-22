"""Decode the synthetic RGBA8 CLI output independently, then compare all samples."""
import base64
import json
import struct
import sys
import zlib


def decode(data):
    png = base64.b64decode(data, validate=True)
    assert png[:8] == b"\x89PNG\r\n\x1a\n"
    at, packed = 8, bytearray()
    while at < len(png):
        size, kind = struct.unpack_from(">I4s", png, at)
        data = png[at + 8 : at + 8 + size]
        assert zlib.crc32(kind + data) == struct.unpack_from(">I", png, at + 8 + size)[0]
        at += size + 12
        if kind == b"IHDR":
            width, height, depth, color, compression, filtering, interlace = struct.unpack(">IIBBBBB", data)
            assert (depth, color, compression, filtering, interlace) == (8, 6, 0, 0, 0)
            assert 1 <= width <= 2 and 1 <= height <= 2
        elif kind == b"IDAT":
            packed.extend(data)
        elif kind == b"IEND":
            break
    assert at == len(png) and kind == b"IEND"
    raw = zlib.decompress(packed)
    stride, previous, pixels = width * 4, bytes(width * 4), []
    assert len(raw) == height * (1 + stride)
    for y in range(height):
        offset = y * (1 + stride)
        mode, row = raw[offset], bytearray(raw[offset + 1 : offset + 1 + stride])
        assert mode <= 4
        for x in range(stride):
            a, b, c = (row[x - 4] if x >= 4 else 0), previous[x], (previous[x - 4] if x >= 4 else 0)
            p = a + b - c
            paeth = min((a, b, c), key=lambda v: abs(p - v))
            row[x] = (row[x] + (0, a, b, (a + b) // 2, paeth)[mode]) % 256
        pixels.extend(list(row[i : i + 4]) for i in range(0, stride, 4))
        previous = row
    return {"width": width, "height": height, "rgba": pixels}


with open(sys.argv[1], encoding="utf-8") as result, open(sys.argv[2], encoding="utf-8") as expected:
    assert decode(json.load(result)["png"]) == json.load(expected)
