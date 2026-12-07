import os, struct, sys

def walk_ispe(data, off, end):
    while off + 8 <= end:
        size = struct.unpack(">I", data[off:off+4])[0]
        typ = data[off+4:off+8]
        hdr = 8
        if size == 1:
            size = struct.unpack(">Q", data[off+8:off+16])[0]
            hdr = 16
        if size < hdr or off + size > end:
            return None
        body = off + hdr
        if typ == b"meta":
            r = walk_ispe(data, body + 4, off + size)
            if r: return r
        elif typ in (b"iprp", b"ipco"):
            r = walk_ispe(data, body, off + size)
            if r: return r
        elif typ == b"ispe":
            w, h = struct.unpack(">II", data[body+4:body+12])
            if w > 0 and h > 0:
                return (w, h)
        off += size
    return None

# 找宿主机挂载的 photos 目录里的 heic
import subprocess
src = subprocess.run(["docker", "inspect", "tutupic", "--format", "{{range .Mounts}}{{.Source}} -> {{.Destination}}\n{{end}}"], capture_output=True, text=True).stdout
print("mounts:", src.strip())
photos = None
for line in src.strip().splitlines():
    if "-> /data/photos" in line:
        photos = line.split("->")[0].strip()
print("photos host path:", photos)
found = []
for root, dirs, files in os.walk(photos):
    for f in files:
        if f.lower().endswith((".heic", ".heif")):
            found.append(os.path.join(root, f))
    if len(found) >= 5:
        break
print("heic samples:", len(found))
for p in found[:5]:
    with open(p, "rb") as fh:
        data = fh.read()
    print(os.path.basename(p), os.path.getsize(p), "->", walk_ispe(data, 0, len(data)))
