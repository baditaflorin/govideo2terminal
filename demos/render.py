#!/usr/bin/env python3
"""Turn a recording from record.py into an animated GIF.

    render.py scene.jsonl scene.gif [--fps 10] [--max-gap 0.8] [--tail 2.5]

The recording is replayed through a small terminal emulator that understands
what govideo2terminal writes (colours, cursor moves, the alternate screen), and
each frame is drawn with Pillow: a cell is a coloured rectangle, a half block
(the upper half block character) is two rectangles, other characters come from a monospace font. ffmpeg
assembles the frames into a GIF.

Needs: Python 3, Pillow, ffmpeg, and a monospace TrueType font (DejaVu Sans
Mono is found automatically on most Linux systems and macOS).
"""
import argparse
import base64
import codecs
import json
import os
import shutil
import subprocess
import sys
import tempfile

from PIL import Image, ImageDraw, ImageFont

DEFAULT_FG = (212, 212, 212)
DEFAULT_BG = (30, 30, 30)
CELL_W, CELL_H, FONT_SIZE = 8, 16, 13
FONTS = [
    "/usr/share/fonts/truetype/dejavu/DejaVuSansMono.ttf",
    "/usr/share/fonts/dejavu/DejaVuSansMono.ttf",
    "/Library/Fonts/DejaVuSansMono.ttf",
    "/System/Library/Fonts/Menlo.ttc",
    "/System/Library/Fonts/Monaco.ttf",
]

BASIC = [  # the 16 ANSI colours
    (0, 0, 0), (205, 49, 49), (13, 188, 121), (229, 229, 16), (36, 114, 200), (188, 63, 188), (17, 168, 205), (229, 229, 229),
    (102, 102, 102), (241, 76, 76), (35, 209, 139), (245, 245, 67), (59, 142, 234), (214, 112, 214), (41, 184, 219), (255, 255, 255),
]


def palette256(n):
    if n < 16:
        return BASIC[n]
    if n < 232:
        n -= 16
        level = [0, 95, 135, 175, 215, 255]
        return (level[n // 36], level[n // 6 % 6], level[n % 6])
    v = 8 + 10 * (n - 232)
    return (v, v, v)


class Screen:
    """A small terminal: a grid of cells, a cursor, and two screens (main and alternate)."""

    def __init__(self, cols, rows):
        self.cols, self.rows = cols, rows
        self.main = self.blank()
        self.alt = self.blank()
        self.cells = self.main
        self.r = self.c = 0
        self.fg = self.bg = None
        self.reverse = False
        self.saved_main_cursor = (0, 0)
        self.decoder = codecs.getincrementaldecoder("utf-8")("replace")
        self.state = "text"
        self.params = ""

    def blank(self):
        return [[(" ", None, None, False) for _ in range(self.cols)] for _ in range(self.rows)]

    def feed(self, data):
        for ch in self.decoder.decode(data):
            self.put(ch)

    def put(self, ch):
        s = self.state
        if s == "text":
            if ch == "\x1b":
                self.state = "esc"
            elif ch == "\r":
                self.c = 0
            elif ch == "\n":
                self.linefeed()
            elif ch == "\b":
                self.c = max(0, self.c - 1)
            elif ch == "\t":
                self.c = min(self.cols - 1, (self.c // 8 + 1) * 8)
            elif ch == "\x07" or ord(ch) < 32:
                pass
            else:
                if self.c >= self.cols:  # the pending wrap: wrap now
                    self.c = 0
                    self.linefeed()
                self.cells[self.r][self.c] = (ch, self.fg, self.bg, self.reverse)
                self.c += 1
        elif s == "esc":
            if ch == "[":
                self.state, self.params = "csi", ""
            elif ch in "]_P^X":  # OSC, APC, DCS, PM, SOS: text up to a terminator, ignored
                self.state = "string"
            else:
                self.state = "text"
        elif s == "csi":
            if "\x40" <= ch <= "\x7e":
                self.csi(self.params, ch)
                self.state = "text"
            else:
                self.params += ch
        elif s == "string":
            if ch == "\x07":
                self.state = "text"
            elif ch == "\x1b":
                self.state = "string_esc"
        elif s == "string_esc":
            self.state = "text"  # ESC \ ends the string; anything else ends it too

    def linefeed(self):
        if self.r == self.rows - 1:
            self.cells.pop(0)
            self.cells.append([(" ", None, None, False) for _ in range(self.cols)])
        else:
            self.r += 1

    def csi(self, params, final):
        private = params.startswith("?")
        nums = [int(p) if p.isdigit() else 0 for p in params.lstrip("?").split(";")] if params.lstrip("?") else []
        n = nums[0] if nums and nums[0] > 0 else 1
        if final in "Hf":
            self.r = min(self.rows - 1, max(0, (nums[0] if len(nums) > 0 and nums[0] else 1) - 1))
            self.c = min(self.cols - 1, max(0, (nums[1] if len(nums) > 1 and nums[1] else 1) - 1))
        elif final == "A":
            self.r = max(0, self.r - n)
        elif final == "B":
            self.r = min(self.rows - 1, self.r + n)
        elif final == "C":
            self.c = min(self.cols - 1, self.c + n)
        elif final == "D":
            self.c = max(0, self.c - n)
        elif final == "G":
            self.c = min(self.cols - 1, n - 1)
        elif final == "J":
            mode = nums[0] if nums else 0
            if mode == 2:
                self.cells[:] = self.blank()
            elif mode == 0:
                self.erase_line(self.r, self.c, self.cols)
                for r in range(self.r + 1, self.rows):
                    self.erase_line(r, 0, self.cols)
        elif final == "K":
            mode = nums[0] if nums else 0
            if mode == 2:
                self.erase_line(self.r, 0, self.cols)
            elif mode == 0:
                self.erase_line(self.r, self.c, self.cols)
            elif mode == 1:
                self.erase_line(self.r, 0, self.c + 1)
        elif final == "m":
            self.sgr(nums or [0])
        elif private and final in "hl" and 1049 in nums:
            if final == "h":
                self.saved_main_cursor = (self.r, self.c)
                self.cells = self.alt = self.blank()
            else:
                self.cells = self.main
                self.r, self.c = self.saved_main_cursor
        # every other sequence (cursor visibility, synchronized output, ...) has no visible effect here

    def erase_line(self, r, c0, c1):
        for c in range(c0, c1):
            self.cells[r][c] = (" ", None, None, False)

    def sgr(self, nums):
        i = 0
        while i < len(nums):
            n = nums[i]
            if n == 0:
                self.fg = self.bg = None
                self.reverse = False
            elif n == 7:
                self.reverse = True
            elif n == 27:
                self.reverse = False
            elif 30 <= n <= 37:
                self.fg = BASIC[n - 30]
            elif 90 <= n <= 97:
                self.fg = BASIC[n - 90 + 8]
            elif 40 <= n <= 47:
                self.bg = BASIC[n - 40]
            elif 100 <= n <= 107:
                self.bg = BASIC[n - 100 + 8]
            elif n == 39:
                self.fg = None
            elif n == 49:
                self.bg = None
            elif n in (38, 48) and i + 1 < len(nums):
                mode = nums[i + 1]
                if mode == 5 and i + 2 < len(nums):
                    colour = palette256(nums[i + 2])
                    i += 2
                elif mode == 2 and i + 4 < len(nums):
                    colour = tuple(min(255, v) for v in nums[i + 2:i + 5])
                    i += 4
                else:
                    colour = None
                if colour is not None:
                    if n == 38:
                        self.fg = colour
                    else:
                        self.bg = colour
            i += 1


def load_font(path):
    for candidate in ([path] if path else []) + FONTS:
        if candidate and os.path.exists(candidate):
            return ImageFont.truetype(candidate, FONT_SIZE)
    sys.exit("no monospace font found: pass --font /path/to/a.ttf")


def draw(screen, font):
    img = Image.new("RGB", (screen.cols * CELL_W, screen.rows * CELL_H), DEFAULT_BG)
    d = ImageDraw.Draw(img)
    for r, row in enumerate(screen.cells):
        y = r * CELL_H
        for c, (ch, fg, bg, reverse) in enumerate(row):
            fgc, bgc = fg or DEFAULT_FG, bg or DEFAULT_BG
            if reverse:
                fgc, bgc = bgc, fgc
            x = c * CELL_W
            if ch == "▀":  # upper half block: the top pixel is the foreground, the bottom the background
                d.rectangle([x, y, x + CELL_W - 1, y + CELL_H // 2 - 1], fill=fgc)
                d.rectangle([x, y + CELL_H // 2, x + CELL_W - 1, y + CELL_H - 1], fill=bgc)
                continue
            if bgc != DEFAULT_BG:
                d.rectangle([x, y, x + CELL_W - 1, y + CELL_H - 1], fill=bgc)
            if ch != " ":
                d.text((x, y), ch, font=font, fill=fgc)
    return img


def timeline(events, max_gap):
    """Shorten every silence longer than max_gap, so a wait does not fill the GIF."""
    out, shift, last = [], 0.0, 0.0
    for e in events:
        t = e["t"]
        if t - last > max_gap:
            shift += (t - last) - max_gap
        last = t
        out.append((t - shift, base64.b64decode(e["b"])))
    return out


def main():
    ap = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    ap.add_argument("recording")
    ap.add_argument("gif")
    ap.add_argument("--fps", type=float, default=10)
    ap.add_argument("--max-gap", type=float, default=0.8, help="longest silence kept, in seconds")
    ap.add_argument("--tail", type=float, default=2.5, help="seconds to hold the last picture")
    ap.add_argument("--font", default=None)
    ap.add_argument("--frames-dir", default=None, help="keep the PNG frames here (default: a temporary folder)")
    ap.add_argument("--png", type=float, action="append", default=[], help="also save a PNG of the screen at this second")
    args = ap.parse_args()

    with open(args.recording) as f:
        header = json.loads(f.readline())
        events = [json.loads(line) for line in f if line.strip()]
    screen = Screen(header["cols"], header["rows"])
    font = load_font(args.font)
    steps = timeline(events, args.max_gap)
    end = steps[-1][0] + args.tail
    total = int(end * args.fps) + 1

    frames = args.frames_dir or tempfile.mkdtemp(prefix="g2t-frames-")
    os.makedirs(frames, exist_ok=True)
    pngs = sorted(args.png)
    i = 0
    for k in range(total):
        t = k / args.fps
        while i < len(steps) and steps[i][0] <= t:
            screen.feed(steps[i][1])
            i += 1
        img = draw(screen, font)
        img.save(os.path.join(frames, f"{k:05d}.png"))
        while pngs and t >= pngs[0]:
            img.save(f"{os.path.splitext(args.gif)[0]}-{pngs.pop(0):.1f}s.png")

    palette = "split[a][b];[a]palettegen=max_colors=200:stats_mode=diff[p];[b][p]paletteuse=dither=bayer:bayer_scale=4:diff_mode=rectangle"
    subprocess.run(
        ["ffmpeg", "-v", "error", "-y", "-framerate", str(args.fps), "-i", os.path.join(frames, "%05d.png"),
         "-vf", palette, "-loop", "0", args.gif],
        check=True,
    )
    if not args.frames_dir:
        shutil.rmtree(frames, ignore_errors=True)
    size = os.path.getsize(args.gif) / 1e6
    print(f"{args.gif}: {total} frames, {end:.1f}s, {size:.1f} MB", file=sys.stderr)


if __name__ == "__main__":
    main()
