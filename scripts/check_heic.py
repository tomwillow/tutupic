import sqlite3, json
c = sqlite3.connect("/home/jiaoshou/services/tutupic/data/tutupic.db")
row = c.execute("SELECT path, exif_json FROM assets WHERE path LIKE '%.heic' LIMIT 1").fetchone()
print("path:", row[0])
j = json.loads(row[1]) if row[1] else {}
keys = sorted(j.keys())
print("exif keys count:", len(keys))
interesting = [k for k in keys if "Pixel" in k or "Image" in k or "Dimension" in k]
print("dim-related keys:", interesting)
for k in interesting:
    print(" ", k, "=", j[k])
