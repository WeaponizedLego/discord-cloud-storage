"""Render the Shardbox icon (the four-shard mark) as a 1024x1024 PNG.

Pure standard library: shapes are signed distance fields, anti-aliased per
pixel, written with zlib. Run: python3 assets/brand/make_icon.py [size]
"""

import math
import struct
import sys
import zlib
from pathlib import Path

INK = (7, 7, 13)
LIME = (198, 255, 61)
PINK = (255, 61, 139)


def rounded_box(px, py, cx, cy, half, radius):
    """Signed distance from (px, py) to a rounded square."""
    qx = abs(px - cx) - (half - radius)
    qy = abs(py - cy) - (half - radius)
    outside = math.hypot(max(qx, 0.0), max(qy, 0.0))
    return outside + min(max(qx, qy), 0.0) - radius


def over(dst, src, alpha):
    return tuple(d + (s - d) * alpha for d, s in zip(dst, src))


def render(size):
    s = size / 1024  # design units are for a 1024 canvas
    cell, gap, radius, stroke = 232 * s, 56 * s, 48 * s, 26 * s
    span = cell * 2 + gap
    origin = (size - span) / 2
    shards = []  # (centre x, centre y, colour, filled)
    for row in range(2):
        for col in range(2):
            cx = origin + cell / 2 + col * (cell + gap)
            cy = origin + cell / 2 + row * (cell + gap)
            colour = LIME if row == 0 else PINK
            filled = (row, col) in ((0, 0), (1, 1))
            shards.append((cx, cy, colour, filled))

    grid = 64 * s
    centre = size / 2
    rows = []
    for y in range(size):
        line = bytearray([0])  # PNG filter: none
        py = y + 0.5
        for x in range(size):
            px = x + 0.5
            # Ground: ink, a faint lime bloom in the middle, and the site's grid.
            r = math.hypot(px - centre, py - centre) / (size * 0.7)
            c = over(INK, LIME, 0.07 * max(0.0, 1 - r) ** 2)
            on_grid = min(px % grid, py % grid) < 1.5 * s
            if on_grid:
                c = over(c, (255, 255, 255), 0.035)
            # Neon glow around every shard, then the shards themselves.
            for cx, cy, colour, filled in shards:
                d = rounded_box(px, py, cx, cy, cell / 2, radius)
                if d > 0:
                    c = over(c, colour, (0.42 if filled else 0.22) * math.exp(-d / (38 * s)))
            for cx, cy, colour, filled in shards:
                d = rounded_box(px, py, cx, cy, cell / 2, radius)
                if not filled:
                    d = abs(d + stroke / 2) - stroke / 2
                coverage = min(max(0.5 - d, 0.0), 1.0)
                if coverage:
                    c = over(c, colour, coverage)
            line.extend(max(0, min(255, round(v))) for v in c)
        rows.append(bytes(line))
    return b"".join(rows)


def png(size, raw):
    def chunk(kind, data):
        body = kind + data
        return struct.pack(">I", len(data)) + body + struct.pack(">I", zlib.crc32(body) & 0xFFFFFFFF)

    header = struct.pack(">IIBBBBB", size, size, 8, 2, 0, 0, 0)  # 8-bit RGB
    return b"\x89PNG\r\n\x1a\n" + chunk(b"IHDR", header) + chunk(b"IDAT", zlib.compress(raw, 9)) + chunk(b"IEND", b"")


if __name__ == "__main__":
    size = int(sys.argv[1]) if len(sys.argv) > 1 else 1024
    out = Path(__file__).with_name(f"shardbox-icon-{size}.png")
    out.write_bytes(png(size, render(size)))
    print(f"wrote {out} ({out.stat().st_size} bytes)")
