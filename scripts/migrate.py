import sqlite3, os, shutil, subprocess

ROOT = "/home/jiaoshou/services/tutupic"
HOME = "/home/jiaoshou"

print("=== 2. checkpoint WAL ===")
db = ROOT + "/backend/tutupic.db"
c = sqlite3.connect(db)
print("checkpoint:", c.execute("PRAGMA wal_checkpoint(TRUNCATE)").fetchone())
print("assets:", c.execute("SELECT COUNT(*) FROM assets").fetchone()[0])
print("tasks pending:", c.execute("SELECT COUNT(*) FROM tasks WHERE status=?", ("pending",)).fetchone()[0])
c.close()

print("=== 3. move DB ===")
if os.path.exists(db):
    shutil.move(db, ROOT + "/data/tutupic.db")
for ext in ("-shm", "-wal"):
    p = db + ext
    if os.path.exists(p):
        os.remove(p)
print("db size:", os.path.getsize(ROOT + "/data/tutupic.db"))

print("=== 4. rsync cache ===")
src = HOME + "/FILE/.gallery-cache/"
dst = ROOT + "/data/cache/"
subprocess.run(["rsync", "-a", src, dst], check=True)
cnt = subprocess.run("find " + dst + " -name '*_320.jpg' | wc -l", shell=True, capture_output=True, text=True).stdout.strip()
print("cache thumb files:", cnt)

print("=== 5. rsync trash ===")
subprocess.run(["rsync", "-a", HOME + "/FILE/.gallery-trash/", HOME + "/FILE/photos/.tutupic_trash/"], check=True)
print("trash files:", len([f for f in os.listdir(HOME + "/FILE/photos/.tutupic_trash/") if os.path.isfile(HOME + "/FILE/photos/.tutupic_trash/" + f)]))

print("=== done ===")
print("data du:", subprocess.run(["du", "-sh", ROOT + "/data"], capture_output=True, text=True).stdout.strip())
