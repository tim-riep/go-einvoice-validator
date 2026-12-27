"""Checks 1,000,000 synthetic invoices with go-einvoice-validator and the KoSIT
Validator (Java), both as servers, and compares results and speed.

Usage: bench.py REPO [--shards N] [--limit N]

The invoices come in 20 shards of 50,000. For each shard both servers get the
same requests, one server after the other, in changing order. Finished shards are
in results.jsonl; started again, the script goes on with the next one.
"""
import argparse, collections, hashlib, json, os, platform, shutil, subprocess, sys, time, urllib.request, zipfile

import pyarrow.parquet as pq

HERE = os.path.dirname(os.path.abspath(__file__))
os.chdir(HERE)
GH = "https://github.com/itplr-kosit/"
JAR = ("validator.jar", GH + "validator/releases/download/v1.6.3/validator-1.6.3-standalone.jar",
       "799e64befca97d4080e03608c80b85dd5a5ecc5f4ae4f35d1116ec2855b9a7c9")
CFG = ("configuration.zip", GH + "validator-configuration-xrechnung/releases/download/v2026-08-31/"
       "xrechnung-3.0.2-validator-configuration-2026-08-31.zip",
       "2530cd107c414511c5d0462ec10f886910395abfca820db82e83d70bf01221a8")
DATA = ("https://huggingface.co/datasets/sinabis-group/sinabis-1m-synthetic-zugferd-xrechnung/resolve/"
        "322d6aa7d904849af99f6f357655839f2a2c27c3/data/train-%05d-of-00020.parquet")
SHARDS = [
    "b3fb9e866cec6c20b06b9e9baf29e9cc7729cd9d6875b344b47a9a53add43a7b",
    "64d4dbf9bb6461d136227662ef3455475f39972e1ca638bab34c0bacf197a29f",
    "8527b6fcdea150e78eb4a1ce22a68c7a7cd9a6a181d9951aca2419aee97cd6c1",
    "175f15d87627b29f12125286968d29b5e26474a46d3dadc48063796f1ecef8b7",
    "44b4f24ac376c1318f5e86bc1d05a9d20471fbe6a193e8b3cebcdad84e33c366",
    "2fcca8c503bbcf041a98d3bcb406ca84b969a0087e34254352b8dfedf750f7c4",
    "685e2f783ded241f37163a1cb3ba603d7b074df05625006b0d73784cf371dc82",
    "a30f27552be7fed357b98c2a737b5c2d0bd678b33307bfa64804a966a53ed2bb",
    "d0abb247fdc3f008b8d49b5ca6f909f2f7b0461a5c25505a950f3bbf1696305a",
    "29a25b68b93decd6ba213b5176dc72eff69765e0bf48e31a2ffe365e33318791",
    "9510dde7e69d977088297eedaff98a97f58e52f9c3f498d887b2a050e97c1c4f",
    "e008298e55c6e3e0202ea86cef0978dd17ec5574df38f417cdf6415acb35b916",
    "57b73d8831932397c4766fdc631123f6d1873f79dcd0509b91f83ab6cb17c3c5",
    "2abf8b0d0ce2c05387806c73f85f986d062df6aa065679d44d68199c4e56632c",
    "faa6bd360899d30827ff0271ba7941800452d1a1fb26899876a13c0bfd1806b7",
    "b8d16063d56949b4ecdc38b165e7ddcb2932c0f84c7114a5575a07b86518d9c6",
    "0c1a46f0ae43e1f9b01d306f24a48a8b6cd0ccb399f8ce8e0bc678f33da2656e",
    "d3cee2018ca1700ac992de7f560424dd12b3757d207626d9b99cae05c83802a7",
    "a9dcf7c970c70c74ff889d980d3e8cf2fb258142e1d13d0cf9a272be664ee0d0",
    "0bed5bb24ed2bc2b324b255631ed5a17ac62a96aed0a353f119177993f664a02",
]
CPUS = len(os.sched_getaffinity(0)) if hasattr(os, "sched_getaffinity") else os.cpu_count()
PORTS = {"go": 18101, "java": 18102}
WARMUP = 20000


def log(*a):
    print(time.strftime("%H:%M:%S"), *a, flush=True)


def digest(path):
    h = hashlib.sha256()
    with open(path, "rb") as f:
        for b in iter(lambda: f.read(1 << 20), b""):
            h.update(b)
    return h.hexdigest()


def fetch(name, url, sha):
    """Downloads a file unless it is there, and checks it."""
    if os.path.exists(name) and digest(name) == sha:
        return name
    for attempt in range(5):
        try:
            with urllib.request.urlopen(url, timeout=60) as r, open(name + ".part", "wb") as f:
                shutil.copyfileobj(r, f, 1 << 20)
            if digest(name + ".part") == sha:
                os.replace(name + ".part", name)
                return name
            err = "wrong checksum"
        except OSError as e:
            err = e
        log("download failed:", url, err)
        time.sleep(2 ** attempt)
    sys.exit("can not download " + url)


def convert(shard):
    """Writes the invoices of a shard to one file, which the client reads."""
    src = fetch("shard-%02d.parquet" % shard, DATA % shard, SHARDS[shard])
    n = 0
    with open("shard.bin", "wb") as f:
        for b in pq.ParquetFile(src).iter_batches(2000, columns=["idx", "sha256_xml", "xml"]):
            for r in b.to_pylist():
                x = r["xml"].encode()
                if hashlib.sha256(x).hexdigest() != r["sha256_xml"]:
                    sys.exit("invoice %s is damaged" % r["idx"])
                f.write(b"%07d %d\n" % (int(r["idx"]), len(x)) + x)
                n += 1
    return n


class Server:
    def __init__(self, name, cmd):
        self.name, self.url = name, "http://localhost:%d" % PORTS[name]
        self.proc = subprocess.Popen(
            cmd + ["-s", "cfg/scenarios.xml", "-r", "cfg", "-D", "-G", "-T", str(CPUS), "-P", str(PORTS[name])],
            stdin=subprocess.DEVNULL, stdout=open(name + ".log", "a"), stderr=subprocess.STDOUT)
        for _ in range(300):
            if self.proc.poll() is not None:
                sys.exit("%s ended, see %s.log" % (name, name))
            try:
                urllib.request.urlopen(self.url + "/server/health", timeout=5).close()
                return
            except OSError:
                time.sleep(0.2)
        sys.exit(name + " does not answer")

    def usage(self):
        """CPU seconds so far and peak memory in MB."""
        pid = self.proc.pid
        with open("/proc/%d/stat" % pid) as f:
            v = f.read().rsplit(")", 1)[1].split()
        with open("/proc/%d/status" % pid) as f:
            peak = next(int(l.split()[1]) for l in f if l.startswith("VmHWM"))
        return (int(v[11]) + int(v[12])) / os.sysconf("SC_CLK_TCK"), peak / 1024

    def load(self, out, limit):
        before = self.usage()[0]
        r = json.loads(subprocess.check_output(["./load", self.url, "shard.bin", out, str(CPUS), str(limit)]))
        if self.proc.poll() is not None:
            sys.exit("%s ended, see %s.log" % (self.name, self.name))
        after, peak = self.usage()
        r.update(cpu_seconds=round(after - before, 2), peak_mb=round(peak))
        return r


def rows(path):
    with open(path) as f:
        return {p[0]: p[1:] for p in (l.rstrip("\n").split("\t") for l in f)}


def compare(shard, servers):
    """Compares status, recommendation and message codes of every invoice."""
    a, b = (rows("out/%02d-%s.tsv" % (shard, s)) for s in ("go", "java"))
    diff = sorted(k for k in a.keys() | b.keys() if a.get(k, [])[:3] != b.get(k, [])[:3])
    if diff:
        os.makedirs("differences", exist_ok=True)
        with open("differences/%02d.tsv" % shard, "w") as f:
            for k in diff:
                f.write("%s\tgo\t%s\tjava\t%s\n" % (k, a.get(k, [])[:3], b.get(k, [])[:3]))
        keep = set(diff[:5])
        with open("shard.bin", "rb") as f:
            while keep and (h := f.readline()):
                k, n = h.decode().split()
                x = f.read(int(n))
                if k in keep:
                    keep.discard(k)
                    open("differences/%s.xml" % k, "wb").write(x)
                    for s in servers.values():
                        q = urllib.request.Request(s.url + "/" + k + ".xml", x, {"Content-Type": "application/xml"})
                        try:
                            t = urllib.request.urlopen(q, timeout=120).read()
                        except urllib.error.HTTPError as e:
                            t = e.read()
                        except OSError as e:
                            t = str(e).encode()
                        open("differences/%s-%s-report.xml" % (k, s.name), "wb").write(t)
    count = lambda r: dict(collections.Counter(v[0] + " " + v[1] for v in r.values()))
    return dict(different=len(diff), go_results=count(a), java_results=count(b))


def done():
    if not os.path.exists("results.jsonl"):
        return []
    with open("results.jsonl") as f:
        return [json.loads(l) for l in f if l.strip()]


def summary(total):
    rs = done()
    out = ["| | go-einvoice-validator | KoSIT Validator 1.6.3 |", "|---|---|---|"]
    cols = {}
    for s in ("go", "java"):
        n = sum(r[s]["n"] for r in rs)
        sec = sum(r[s]["seconds"] for r in rs)
        lat = sorted(int(v[3]) for r in rs for v in rows("out/%02d-%s.tsv" % (r["shard"], s)).values())
        q = lambda p: "%.1f ms" % (lat[int(p * (len(lat) - 1))] / 1000)
        rates = sorted(r[s]["n"] / r[s]["seconds"] for r in rs)
        cols[s] = ["{:,}".format(n), "%d min %02d s" % divmod(round(sec), 60), "{:,.0f}".format(n / sec),
                   "{:,.0f} to {:,.0f}".format(rates[0], rates[-1]),
                   "%.2f ms" % (1000 * sum(r[s]["cpu_seconds"] for r in rs) / n), q(.5), q(.95), q(.99),
                   "%d MB" % max(r[s]["peak_mb"] for r in rs), str(sum(r[s]["failed"] for r in rs))]
    names = ["Invoices", "Total time", "Invoices per second", "Range over the shards", "CPU time per invoice",
             "Median response time", "95th percentile", "99th percentile", "Peak memory", "Failed requests"]
    out += ["| %s | %s | %s |" % x for x in zip(names, cols["go"], cols["java"])]
    res = {s: collections.Counter() for s in cols}
    for r in rs:
        for s in cols:
            res[s].update(r[s + "_results"])
    out += ["", "Shards finished: %d of %d" % (len(rs), total),
            "Invoices with a different status, recommendation or message code: %d" % sum(r["different"] for r in rs),
            "Results (HTTP status and recommendation): go %s, java %s" % (dict(res["go"]), dict(res["java"])),
            "Machine: " + open("machine.txt").read().strip() if os.path.exists("machine.txt") else ""]
    text = "\n".join(out) + "\n"
    open("summary.md", "w").write(text)
    print(text, flush=True)


def machine(repo):
    run = lambda *c, **k: subprocess.run(c, stdout=subprocess.PIPE, stderr=subprocess.STDOUT, text=True, **k).stdout
    cpu = next((l.split(":", 1)[1].strip() for l in open("/proc/cpuinfo") if l.startswith("model name")), platform.machine())
    mem = int(open("/proc/meminfo").readline().split()[1]) / 1048576
    text = "%s, %d CPUs, %.0f GB, %s; %s; commit %s; %s" % (
        cpu, CPUS, mem, platform.platform(), run("java", "-version").splitlines()[0],
        run("git", "rev-parse", "--short", "HEAD", cwd=repo).strip(), run("go", "version", cwd=repo).strip())
    open("machine.txt", "w").write(text + "\n")
    log(text)


def main():
    p = argparse.ArgumentParser()
    p.add_argument("repo", help="checkout of go-einvoice-validator")
    p.add_argument("--shards", type=int, default=len(SHARDS))
    p.add_argument("--limit", type=int, default=0, help="invoices per shard, for a trial run; 0 is all")
    a = p.parse_args()
    repo = os.path.abspath(a.repo)
    finished = {r["shard"] for r in done()}
    todo = [i for i in range(a.shards) if i not in finished]
    if not todo:
        return summary(a.shards)
    os.makedirs("out", exist_ok=True)
    fetch(*JAR)
    with zipfile.ZipFile(fetch(*CFG)) as z:
        z.extractall("cfg")
    subprocess.check_call(["go", "build", "-o", HERE + "/validator", "./cmd/go-einvoice-validator"], cwd=repo)
    subprocess.check_call(["go", "build", "-o", "load", "load.go"])
    machine(repo)
    servers = {}
    try:
        servers["go"] = Server("go", ["./validator"])
        # Without nodelay, each answer of Java's HTTP server waits about 40 ms
        # on Linux (Nagle's algorithm and delayed acknowledgements).
        servers["java"] = Server("java", ["java", "-Dsun.net.httpserver.nodelay=true", "-jar", JAR[0]])
        for k, shard in enumerate(todo):
            n = convert(shard)
            if k == 0:
                log("warm-up")
                for s in servers.values():
                    s.load("warmup.tsv", min(WARMUP, a.limit or WARMUP))
            r = {"shard": shard}
            for s in ("go", "java") if shard % 2 == 0 else ("java", "go"):
                r[s] = servers[s].load("out/%02d-%s.tsv" % (shard, s), a.limit)
                if r[s]["n"] != (min(n, a.limit) if a.limit else n):
                    sys.exit("invoices are missing")
            r.update(compare(shard, servers))
            with open("results.jsonl", "a") as f:
                f.write(json.dumps(r) + "\n")
            os.remove("shard-%02d.parquet" % shard)
            log("shard %d done:" % shard, *("%s %.0f/s," % (s, r[s]["n"] / r[s]["seconds"]) for s in ("go", "java")),
                "different:", r["different"])
    finally:
        for s in servers.values():
            s.proc.terminate()
            s.proc.wait()
    summary(a.shards)
    log("finished")


main()
