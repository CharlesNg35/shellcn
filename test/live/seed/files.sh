#!/bin/sh
# Seeds a file-server root with the shared edge-case tree.
# Usage: files.sh <dir> [owner] [--no-symlinks]
set -eu
dir=$1
owner=${2:-}
links=${3:-}
marker=/tmp/live-seed-done

[ -f "$marker" ] && exit 0
mkdir -p "$dir"
cd "$dir"

mkdir -p many nested/level-1/level-2/level-3/level-4 "with space" "ünïcødé 目录" empty-dir
(cd many && printf 'file-%05d.txt\n' $(seq 1 20000) | xargs touch)
printf 'deep\n' > nested/level-1/level-2/level-3/level-4/deep.txt
printf 'hello from a spaced name\n' > "with space/a file with spaces.txt"
printf 'unicode content: héllo wörld 你好 🚀\n' > "ünïcødé 目录/naïve-文件 🚀.txt"
printf 'hidden\n' > .hidden-file
printf 'live seed readme\n' > README.txt
yes 'The quick brown fox jumps over the lazy dog 0123456789 live seed text line' | head -c 5242880 > text-5mb.txt
head -c 52428800 /dev/urandom > binary-50mb.bin

if [ "$links" != "--no-symlinks" ]; then
  ln -s README.txt link-to-readme
  ln -s nested link-to-nested
  ln -s does-not-exist broken-link
fi

[ -n "$owner" ] && chown -R "$owner" "$dir"
touch "$marker"
