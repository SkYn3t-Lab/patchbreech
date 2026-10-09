"""Join the pictures tools/readme-shots.py took into assets/screens/tour.gif, the README's tour.

    make-tour.py [seconds per page, default 6]

Needs Pillow. Each page stays on screen for the same time, in the order of
the portal's own tabs, and the tour repeats. Every frame gets its own 256
colours, which keeps the amber, the green and the red that one shared
palette would lose.
"""
import os
import sys
from PIL import Image

PAGES = ["login", "overview", "dashboards", "devices", "device", "patches", "vulnerabilities", "security-settings", "inventory", "software", "containers", "support", "rules", "reports", "jobs", "rollout", "job", "jobform", "policies", "policy", "scripts", "tags", "activity", "logs", "settings", "accounts", "roles", "account"]
seconds = int(sys.argv[1]) if len(sys.argv) > 1 else 6
here = os.path.join(os.path.dirname(os.path.dirname(os.path.abspath(__file__))), "assets", "screens")

frames = [Image.open(os.path.join(here, p + ".png")).convert("RGB").quantize(colors=256, method=Image.FASTOCTREE, dither=Image.NONE) for p in PAGES]
if len({f.size for f in frames}) != 1:
    sys.exit("the pictures are not all the same size")
out = os.path.join(here, "tour.gif")
frames[0].save(out, save_all=True, append_images=frames[1:], duration=seconds * 1000, loop=0, optimize=True)
print("assets/screens/tour.gif", frames[0].size, len(frames), "pages,", seconds, "seconds each,", os.path.getsize(out) // 1024, "KB")
