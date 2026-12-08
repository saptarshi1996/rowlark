#!/bin/sh
# Prints the sizes and memory use quoted in README.md. Builds the app, then
# quits and reopens it, so save anything typed in it first, and leave the app
# alone while it is measured. macOS only.
set -eu
cd "$(dirname "$0")/.."
pkill -x rowlark || true
dmg=$(scripts/make-dmg.sh | tail -1)
open Rowlark.app
sleep 15 # let the window and its web view settle

python3 -I - "$dmg" <<'PY'
import ctypes, os, re, subprocess, sys

def out(*command):
    return subprocess.run(command, capture_output=True, text=True).stdout

app = int(out("pgrep", "-x", "rowlark").split()[0])
# The web view runs in processes of its own, which macOS counts as the app's.
owner = ctypes.CDLL(None).responsibility_get_pid_responsible_for_pid
memory = 0.0
for pid in out("ps", "-axo", "pid=").split():
    if owner(int(pid)) == app:
        found = re.search(r"Footprint:\s*([\d.]+) ([KMG])B", out("footprint", pid))
        if found:
            memory += float(found[1]) * {"K": 1 / 1024, "M": 1, "G": 1024}[found[2]]

installed = sum(os.path.getsize(os.path.join(folder, name))
                for folder, _, names in os.walk("Rowlark.app") for name in names)
print(f"Download (.dmg):        {os.path.getsize(sys.argv[1]) / 1e6:.0f} MB")
print(f"Installed:              {installed / 1e6:.0f} MB")
print(f"Memory, just opened:    {memory:.0f} MB")
PY
