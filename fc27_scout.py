#!/usr/bin/env python3
"""List the youth players on your scouts' reports in an EA FC 27 career save,
with their exact overall and potential. Never writes to the save."""
import argparse
import csv
import datetime as dt
import re
import struct
import sys
from pathlib import Path

from t3db import SaveError, load_payload, load_tables

POSITIONS = {0: "GK", 3: "RB", 5: "CB", 7: "LB", 10: "CDM", 12: "RM", 14: "CM",
             16: "LM", 18: "CAM", 23: "RW", 25: "ST", 27: "LW"}
NATIONS = {7: "Belgium", 13: "Denmark", 14: "England", 18: "France", 21: "Germany",
           27: "Italy", 34: "Netherlands", 36: "Norway", 38: "Portugal", 45: "Spain",
           46: "Sweden", 52: "Argentina", 54: "Brazil", 95: "United States"}
# (field code, value offset). In FC 27 the players table stores id + 1.
PLAYER = {"id": ("ykFq", -1), "ovr": ("UERs", 1), "pot": ("mpuH", 1),
          "birth": ("WVIU", 0), "nation": ("enmm", 0), "joined": ("vTpl", 0),
          "pos1": ("wZQU", 0), "pos2": ("NgVS", -1)}
SCOUT = {"id": ("Ekyv", 0)}
# Known players and birth dates, used to detect a changed id offset.
ANCHORS = {239085: "2000-07-21", 231747: "1998-12-20", 252371: "2003-06-29",
           203376: "1991-07-08", 212831: "1992-10-02", 230621: "1999-02-25"}
ENTRY = 22


def date(n):
    return dt.date(1582, 10, 14) + dt.timedelta(days=n)


def age(born, today):
    return today.year - born.year - ((today.month, today.day) < (born.month, born.day))


def parse_reports(data, pos, nscouts, known):
    """Parse the report block at pos into {scout id: [player ids]}, or None."""
    reports = {}
    p = pos + 5
    for _ in range(nscouts):
        if p + 11 > len(data):
            return None
        scout, = struct.unpack_from("<I", data, p)
        n, = struct.unpack_from("<I", data, p + 7)
        if scout > 2 or scout in reports or data[p + 4] != 1 or data[p + 6] != 1 or n > 100:
            return None
        p += 11
        ids = []
        for _ in range(n):
            if data[p:p + 2] != b"\x01\x01":
                return None
            pid, = struct.unpack_from("<I", data, p + 2)
            if pid not in known:
                return None
            ids.append(pid)
            p += ENTRY
        if data[p:p + 1] != b"\x01":
            return None
        p += 5
        reports[scout] = ids
    return reports


def find_reports(data, scouts, known):
    found = []
    sig = b"\x01" + struct.pack("<I", len(scouts))
    for m in re.finditer(re.escape(sig), data):
        rep = parse_reports(data, m.start(), len(scouts), known)
        if rep and set(rep) == scouts and any(rep.values()):
            found.append(rep)
    if len(found) > 1:
        raise SaveError("found more than one possible scout report; format may have changed")
    return found[0] if found else {}


def find_name(data, pid):
    """Generated names: id, then length-prefixed first name, surname, shirt name, alias."""
    for m in re.finditer(re.escape(struct.pack("<I", pid) + b"\x01"), data):
        p, parts = m.start() + 4, []
        for _ in range(4):
            if data[p:p + 1] != b"\x01" or p + 5 > len(data):
                break
            n, = struct.unpack_from("<I", data, p + 1)
            if n > 60:
                break
            try:
                parts.append(data[p + 5:p + 5 + n].decode("utf-8"))
            except UnicodeDecodeError:
                break
            p += 5 + n
        if len(parts) == 4 and parts[1] and all(s.isprintable() for s in parts):
            return f"{parts[0]} {parts[1]}".strip()
    return f"(player {pid})"


def analyze(path):
    data = load_payload(path)
    tables = load_tables(data)
    if "CZUM" not in tables or "zlrC" not in tables:
        raise SaveError("no career player/scout tables found; is this a manager career save?")
    players = {r["id"]: r for r in tables["CZUM"].rows(PLAYER)}
    present = [i for i in ANCHORS if i in players]
    if present and not any(date(players[i]["birth"]).isoformat() == ANCHORS[i] for i in present):
        raise SaveError("player ids don't line up; EA probably changed the format")
    scouts = {r["id"] for r in tables["zlrC"].rows(SCOUT)}
    if not scouts:
        return []
    today = max(date(p["joined"]) for p in players.values())
    out = []
    for scout, ids in sorted(find_reports(data, scouts, players).items()):
        for pid in ids:
            p = players[pid]
            born = date(p["birth"])
            if not 12 <= age(born, today) <= 20 or p["pot"] < p["ovr"]:
                raise SaveError(f"implausible data for player {pid}; format may have changed")
            pos = [POSITIONS.get(x, f"?{x}") for x in (p["pos1"], p["pos2"]) if x >= 0]
            out.append({"scout": scout + 1, "name": find_name(data, pid), "pos": "/".join(pos),
                        "age": age(born, today), "nation": NATIONS.get(p["nation"], f"#{p['nation']}"),
                        "overall": p["ovr"], "potential": p["pot"],
                        "found": date(p["joined"]).isoformat()})
    return sorted(out, key=lambda r: (-r["potential"], -r["overall"]))


def newest_save(folder):
    saves = [p for p in folder.iterdir() if p.is_file() and p.name.startswith("CmMgrC")]
    if not saves:
        raise SaveError(f"no CmMgrC* saves in {folder}")
    return max(saves, key=lambda p: p.stat().st_mtime)


def main():
    ap = argparse.ArgumentParser(description=__doc__)
    ap.add_argument("save", type=Path, help="save file, or a folder (uses the newest CmMgrC* in it)")
    ap.add_argument("--min-potential", type=int, default=0, metavar="N")
    ap.add_argument("--new", action="store_true", help="only players from the latest report date")
    ap.add_argument("--csv", action="store_true", help="print CSV instead of a table")
    a = ap.parse_args()
    try:
        path = newest_save(a.save) if a.save.is_dir() else a.save
        rows = analyze(path)
    except (SaveError, OSError) as e:
        sys.exit(f"error: {e}")
    if a.new and rows:
        latest = max(r["found"] for r in rows)
        rows = [r for r in rows if r["found"] == latest]
    rows = [r for r in rows if r["potential"] >= a.min_potential]
    if not rows:
        print("No matching players on your scouts' reports.", file=sys.stderr)
        return
    cols = list(rows[0])
    if a.csv:
        w = csv.DictWriter(sys.stdout, cols)
        w.writeheader()
        w.writerows(rows)
        return
    print(f"Save: {path.name}\n")
    width = {c: max(len(c), *(len(str(r[c])) for r in rows)) for c in cols}
    for r in [{c: c.capitalize() for c in cols}] + rows:
        print("  ".join(str(r[c]).ljust(width[c]) for c in cols).rstrip())


if __name__ == "__main__":
    main()
