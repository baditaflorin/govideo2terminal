#!/bin/sh
# Record a scene of scenes.json and turn it into a GIF.
#
#   demos/make.sh demo            record and render docs/media/demo.gif
#   demos/make.sh record demo     record only (demos/recordings/demo.jsonl)
#   demos/make.sh render demo     render only, from the recording on disk
#
# The recording runs the real govideo2terminal, so it must be on PATH, along
# with ffmpeg. Rendering needs Python 3, Pillow, ffmpeg and a monospace font.
# Heavy work (decoding and drawing frames) belongs on a build machine, not a
# laptop: record where the network is allowed, render anywhere.
set -eu

here=$(cd "$(dirname "$0")" && pwd)
root=$(dirname "$here")
action=all
if [ "$1" = record ] || [ "$1" = render ]; then
  action=$1
  shift
fi
scene=$1

field() { python3 -c "import json,sys; v=json.load(open('$here/scenes.json'))['$scene']['$1']; print(json.dumps(v) if isinstance(v,(list,dict)) else v)"; }

mkdir -p "$here/recordings" "$root/docs/media"
rec="$here/recordings/$scene.jsonl"
gif="$root/docs/media/$scene.gif"

if [ "$action" = all ] || [ "$action" = record ]; then
  python3 "$here/record.py" --out "$rec" \
    --cols "$(field cols)" --rows "$(field rows)" \
    --type "$(field type)" --keys "$(field keys)" --end "$(field end)" \
    -- $(python3 -c "import json; print(' '.join(json.load(open('$here/scenes.json'))['$scene']['cmd']))")
fi
if [ "$action" = all ] || [ "$action" = render ]; then
  python3 "$here/render.py" "$rec" "$gif" \
    --fps "$(field fps)" --max-gap "$(field max_gap)" --tail "$(field tail)"
fi
