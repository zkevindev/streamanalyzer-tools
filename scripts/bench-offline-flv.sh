#!/usr/bin/env bash
# A/B/C over one locally generated H.264/AAC recording. No remote stream is opened.
set -euo pipefail
repo="$(cd "$(dirname "$0")/.." && pwd)"
base="${1:-fb5d7cbfe5af8e0eb0ced06543fb44def1c88efc}"
tmp="$(mktemp -d "${TMPDIR:-/tmp}/streamanalyzer-flv.XXXXXXXX")"
trap 'rm -rf "$tmp"' EXIT
command -v ffprobe >/dev/null
if [[ -n "${STREAMANALYZER_BENCH_FLV:-}" ]]; then
  file="$(cd "$(dirname "$STREAMANALYZER_BENCH_FLV")" && pwd)/$(basename "$STREAMANALYZER_BENCH_FLV")"
else
  file="$tmp/60.flv"
  ffmpeg -hide_banner -loglevel error -nostdin -f lavfi -i 'testsrc2=s=320x180:r=25' \
    -f lavfi -i 'sine=frequency=1000:sample_rate=44100' -t 60 -c:v libx264 -threads 1 \
    -g 50 -bf 2 -pix_fmt yuv420p -c:a aac -f flv "$file"
fi
export STREAMANALYZER_BENCH_FLV="$file" CGO_ENABLED=0 GOMAXPROCS=1
go version
ffprobe -version | sed -n '1p'
python3 - "$file" <<'PY'
import hashlib, os, sys
with open(sys.argv[1], 'rb') as f:
    digest = hashlib.sha256()
    for chunk in iter(lambda: f.read(1 << 20), b''):
        digest.update(chunk)
    print(f'input {os.fstat(f.fileno()).st_size} bytes SHA256 {digest.hexdigest()}')
PY
mkdir "$tmp/base"
git -C "$repo" archive "$base" | tar -xf - -C "$tmp/base"
# All three binaries use the exact same tests and benchmark.
cp "$repo/internal/offline/offline_flv_parity_test.go" "$tmp/base/internal/offline/"
cp -R "$tmp/base" "$tmp/read"
python3 - "$tmp/read/internal/offline/offline_flv.go" <<'PY'
import pathlib, sys
p = pathlib.Path(sys.argv[1])
s = p.read_text()
before = 'newProgressReader(ctx, in,'
if s.count(before) != 1 or '"bufio"' in s:
    sys.exit('Base does not match the unbuffered FLV path; select its original commit.')
p.write_text(s.replace('import (','import (\n\t"bufio"',1).replace(before,'newProgressReader(ctx, bufio.NewReaderSize(in, 64<<10),'))
PY
for mode in base read head; do
  tree="$tmp/$mode"; [[ "$mode" != head ]] || tree="$repo"
  (cd "$tree" && go test -c -o "$tmp/$mode.test" ./internal/offline)
  "$tmp/$mode.test" -test.run '^TestOfflineFLVParity$' -test.v > "$tmp/$mode.log" || { cat "$tmp/$mode.log"; exit 1; }
  cat "$tmp/$mode.log"
  sed -n 's/^.*SHA256 report=/report=/p' "$tmp/$mode.log" > "$tmp/$mode.hash"
  test -s "$tmp/$mode.hash"
  cmp "$tmp/base.hash" "$tmp/$mode.hash"
done
# Rotate ordering so the same implementation does not always run first.
for round in 0 1 2 3 4; do
  case "$((round%3))" in 0) modes=(base read head);; 1) modes=(read head base);; *) modes=(head base read);; esac
  for mode in "${modes[@]}"; do
    "$tmp/$mode.test" -test.run '^$' -test.bench '^BenchmarkOfflineFLV$' -test.benchtime=350ms -test.count=1 \
      | awk -v mode="$mode" '/^Benchmark/{ print mode,$0 }'
  done
done | tee "$tmp/results"
python3 - "$tmp/results" <<'PY'
import collections, statistics, sys
samples = collections.defaultdict(list)
with open(sys.argv[1]) as results:
    for line in results:
        mode, _, _, ns, *_ = line.split()
        samples[mode].append(float(ns)/1e6)
assert all(len(samples[k]) == 5 for k in ('base', 'read', 'head'))
for k in ('base', 'read', 'head'):
    print(f'{k}: median {statistics.median(samples[k]):.3f} ms, range {min(samples[k]):.3f}..{max(samples[k]):.3f}')
PY
