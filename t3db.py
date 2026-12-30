"""Read-only access to EA FC career saves: zstd payload + embedded T3DB databases."""
import shutil
import struct
import subprocess

DB_MAGIC = b"DB\x00\x08\x00\x00\x00\x00"
ZSTD_MAGIC = b"\x28\xb5\x2f\xfd"


class SaveError(Exception):
    pass


def load_payload(path):
    """Return the decompressed save. The file itself is only ever read."""
    with open(path, "rb") as fh:
        raw = fh.read()
    if not raw.startswith(b"FBCHUNKS"):
        raise SaveError("not an EA FC save file (no FBCHUNKS header)")
    pos = raw.find(ZSTD_MAGIC)
    if pos < 16:
        raise SaveError("no compressed data found; the save format may have changed")
    # The two u64s before the zstd frame are the unpacked and packed sizes.
    size, packed = struct.unpack_from("<QQ", raw, pos - 16)
    if not 0 < packed <= len(raw) - pos:
        raise SaveError("bad compressed size; the save is truncated or the format changed")
    data = _unzstd(raw[pos:pos + packed])
    if len(data) != size:
        raise SaveError(f"decompressed to {len(data)} bytes, expected {size}")
    return data


def _unzstd(blob):
    try:
        from compression import zstd  # Python 3.14+
        return zstd.decompress(blob)
    except ImportError:
        pass
    try:
        import zstandard
        return zstandard.ZstdDecompressor().decompressobj().decompress(blob)
    except ImportError:
        pass
    if not shutil.which("zstd"):
        raise SaveError("need zstd: run 'pip install zstandard' or install the zstd command")
    done = subprocess.run(["zstd", "-dcq"], input=blob, capture_output=True)
    if done.returncode:
        raise SaveError("zstd failed: " + done.stderr.decode(errors="replace").strip())
    return done.stdout


class Table:
    def __init__(self, data, pos):
        self.data = data
        self.recsize, = struct.unpack_from("<I", data, pos + 4)
        self.count, = struct.unpack_from("<H", data, pos + 18)
        nfields = data[pos + 24]
        self.fields = {}
        for p in range(pos + 36, pos + 36 + nfields * 16, 16):
            typ, off, name, depth = struct.unpack_from("<II4sI", data, p)
            self.fields[name.decode("latin1")] = (typ, off, depth)
        self.start = pos + 36 + nfields * 16

    def rows(self, columns):
        """Yield live rows. columns: {output name: (field code, value offset)}."""
        missing = [c for c, _ in columns.values() if c not in self.fields]
        if missing:
            raise SaveError(f"unknown table layout, missing fields: {missing}")
        for i in range(self.count):
            s = self.start + i * self.recsize
            raw = self.data[s:s + self.recsize]
            if raw[-1] & 0x80:  # deleted row
                continue
            bits = int.from_bytes(raw, "little")
            row = {}
            for name, (code, low) in columns.items():
                typ, off, depth = self.fields[code]
                if typ == 0:
                    text = raw[off // 8:(off + depth) // 8].split(b"\0")[0]
                    row[name] = text.decode("utf-8", "replace")
                else:
                    row[name] = ((bits >> off) & ((1 << depth) - 1)) + low
            yield row


def load_tables(data):
    """Return {table code: Table} across all databases in the payload."""
    tables = {}
    pos = data.find(DB_MAGIC)
    while pos >= 0:
        size, _, ntab = struct.unpack_from("<III", data, pos + 8)
        base = pos + 24 + ntab * 8 + 4
        for i in range(ntab):
            code, off = struct.unpack_from("<4sI", data, pos + 24 + i * 8)
            tables[code.decode("latin1")] = Table(data, base + off)
        pos = data.find(DB_MAGIC, pos + max(size, 8))
    return tables
