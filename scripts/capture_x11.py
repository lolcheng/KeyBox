"""Capture only the disposable KeyBox release-check window on isolated X11."""

import re
import subprocess
import sys

from PIL import ImageGrab


def value(info, label):
    return int(re.search(rf"^\s*{label}:\s*(-?\d+)", info, re.MULTILINE)[1])


info = subprocess.check_output(["xwininfo", "-name", "KeyBox release check"], text=True)
x = value(info, "Absolute upper-left X")
y = value(info, "Absolute upper-left Y")
width = value(info, "Width")
height = value(info, "Height")
img = ImageGrab.grab(bbox=(x, y, x + width, y + height))
if all(low == high for low, high in img.getextrema()):
    raise SystemExit("native window screenshot is blank")
img.save(sys.argv[1])
