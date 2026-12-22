#!/usr/bin/env bash
# Downloads the recommended face verification models into ./models and verifies
# their SHA-256. Models are gitignored and must be provisioned at deploy time.
#
#   ./scripts/download_face_models.sh
set -euo pipefail
cd "$(dirname "$0")/.."

OUT_DIR="${FACE_MODELS_DIR:-./models}"
mkdir -p "$OUT_DIR"

# sha256sum on Linux, shasum on macOS.
sha256_of() {
  if command -v sha256sum >/dev/null 2>&1; then
    sha256sum "$1" | awk '{print $1}'
  else
    shasum -a 256 "$1" | awk '{print $1}'
  fi
}

verify_sha() {
  local file="$1" want="$2"
  local got
  got="$(sha256_of "$file")"
  [ "$got" = "$want" ]
}

download_http() {
  local name="$1" url="$2" sha="$3"
  local dest="$OUT_DIR/$name"
  if [ -f "$dest" ] && verify_sha "$dest" "$sha"; then
    echo "[ok] $name already present"
    return
  fi
  echo "[..] downloading $name"
  if ! curl -fsSL --retry 3 --max-time 180 -o "$dest.part" "$url"; then
    rm -f "$dest.part"
    echo "[!!] failed to download $name from $url" >&2
    exit 1
  fi
  if ! verify_sha "$dest.part" "$sha"; then
    rm -f "$dest.part"
    echo "[!!] sha256 mismatch for $name" >&2
    exit 1
  fi
  mv "$dest.part" "$dest"
  echo "[ok] $name"
}

# OpenCV Zoo weights live in Git LFS. Try the media host first; if it is
# unreachable (or gated by a proxy), fall back to the GitHub LFS batch API.
download_opencv_lfs() {
  local name="$1" path="$2" oid="$3" size="$4" sha="$5"
  local dest="$OUT_DIR/$name"
  local media_base="${FACE_MODELS_BASE:-https://media.githubusercontent.com/media/opencv/opencv_zoo/main/models}"

  if [ -f "$dest" ] && verify_sha "$dest" "$sha"; then
    echo "[ok] $name already present"
    return
  fi

  echo "[..] downloading $name (Git LFS)"
  if curl -fsSL --max-time 60 -o "$dest.part" "$media_base/$path" 2>/dev/null \
     && verify_sha "$dest.part" "$sha"; then
    mv "$dest.part" "$dest"
    echo "[ok] $name"
    return
  fi
  rm -f "$dest.part"

  if command -v python3 >/dev/null 2>&1; then
    python3 - "$oid" "$size" "$dest.part" "$sha" <<'PY'
import hashlib, json, sys, urllib.request
oid, size, out, sha = sys.argv[1], int(sys.argv[2]), sys.argv[3], sys.argv[4]
body = json.dumps({
    "operation": "download",
    "transfers": ["basic"],
    "objects": [{"oid": oid, "size": size}],
}).encode()
req = urllib.request.Request(
    "https://github.com/opencv/opencv_zoo.git/info/lfs/objects/batch",
    data=body,
    headers={"Accept": "application/vnd.git-lfs+json", "Content-Type": "application/vnd.git-lfs+json"},
)
with urllib.request.urlopen(req, timeout=30) as r:
    info = json.load(r)
obj = info["objects"][0]
if "actions" not in obj:
    raise SystemExit(f"LFS error: {obj}")
href = obj["actions"]["download"]["href"]
with urllib.request.urlopen(href, timeout=180) as resp, open(out, "wb") as f:
    while True:
        chunk = resp.read(1 << 20)
        if not chunk:
            break
        f.write(chunk)
digest = hashlib.sha256(open(out, "rb").read()).hexdigest()
if digest != sha:
    raise SystemExit(f"sha256 mismatch: got {digest}, want {sha}")
PY
    if verify_sha "$dest.part" "$sha"; then
      mv "$dest.part" "$dest"
      echo "[ok] $name"
      return
    fi
    rm -f "$dest.part"
  fi

  echo "[!!] could not download $name. If media.githubusercontent.com is blocked, install python3 (for the GitHub LFS fallback), use 'git lfs', or set FACE_MODELS_BASE to a mirror." >&2
  exit 1
}

download_opencv_lfs \
  "face_detection_yunet_2026may.onnx" \
  "face_detection_yunet/face_detection_yunet_2026may.onnx" \
  "ebafce4e3c118d6554634be5c27ab333b4c047a9a8c3faf1d7cf93101c22f0f0" \
  229738 \
  "ebafce4e3c118d6554634be5c27ab333b4c047a9a8c3faf1d7cf93101c22f0f0"

download_opencv_lfs \
  "face_recognition_sface_2021dec.onnx" \
  "face_recognition_sface/face_recognition_sface_2021dec.onnx" \
  "0ba9fbfa01b5270c96627c4ef784da859931e02f04419c829e83484087c34e79" \
  38696353 \
  "0ba9fbfa01b5270c96627c4ef784da859931e02f04419c829e83484087c34e79"

download_http "best_model_quantized.onnx" \
  "https://raw.githubusercontent.com/facenox/face-antispoof-onnx/main/models/best_model_quantized.onnx" \
  "fde20585635cae62ed1d41796f76b6f8bc4b92cd91ec1cf0f1bc6485d2d587a9"

echo "Models ready in $OUT_DIR"
