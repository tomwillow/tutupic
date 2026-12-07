import sqlite3
c = sqlite3.connect("/home/jiaoshou/services/tutupic/data/tutupic.db")
total = c.execute("SELECT count(*) FROM assets").fetchone()[0]
ok = c.execute("SELECT count(*) FROM assets WHERE width>0 AND height>0").fetchone()[0]
print(f"width>0: {ok} / {total}")
for mt, ok_n, n in c.execute("SELECT media_type, sum(width>0), count(*) FROM assets GROUP BY media_type"):
    print(f"  {mt}: {ok_n}/{n}")
print("--- cr2 samples ---")
for row in c.execute("SELECT path, width, height FROM assets WHERE media_type='cr2' AND width>0 LIMIT 3"):
    print(row)
print("--- heic ---")
print("heic with dims:", c.execute("SELECT sum(width>0), count(*) FROM assets WHERE path LIKE '%.heic'").fetchone())
