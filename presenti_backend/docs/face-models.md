# Face verification models (shortlist & recommendation)

Server-side decisions only: the mobile client captures video, the Go face
inference service produces detector/embedding/liveness evidence, and the Go API
owns challenges, thresholds, encryption, audit and attendance integration.

## Recommended set (licence-checked)

| Role | Model | Licence | Size / input | Notes |
|---|---|---|---|---|
| Detect + align | **YuNet** — `face_detection_yunet_2026may.onnx` (or `2023mar`) from [OpenCV Zoo](https://github.com/opencv/opencv_zoo/tree/main/models/face_detection_yunet) | **MIT** (model dir `LICENSE`; upstream `libfacedetection.train` is BSD-3-Clause) | ~230 KB; 5 landmarks | Fast CPU detector, 5-point alignment landmarks; `2026may` has dynamic input dims |
| Embedding (1:1) | **SFace** — `face_recognition_sface_2021dec.onnx` (or `int8bq`) from [OpenCV Zoo](https://github.com/opencv/opencv_zoo/tree/main/models/face_recognition_sface) | **Apache-2.0** (model dir `LICENSE`) | 38.7 MB FP32 / 10.7 MB int8bq; 112×112 aligned face; 128-d | MobileFaceNet with SFace loss. OpenCV reference cosine threshold is ~0.363 — expose as `FACE_MATCH_THRESHOLD` and calibrate on real consented data |
| Anti-spoof (PAD) | **MiniFAS** via [facenox/face-antispoof-onnx](https://github.com/facenox/face-antispoof-onnx) — `best_model_quantized.onnx` | **Apache-2.0** | 600 KB quantized (1.82 MB FP32); 128×128 RGB | Real-vs-spoof classifier validated on CelebA-Spoof per repo. Applied per sampled video frame with multi-frame aggregation |

**Rejected:** InsightFace `SCRFD` / `ArcFace` model-zoo weights — the InsightFace
repo states its models (trained on their data) are for **non-commercial
research only**.

### Temporal PAD caveat

No licence-clean, production-grade *video-temporal* ONNX anti-spoofing model
was found. The recommendation is **multi-frame PAD**: sample frames from the
1.5–3 s video with `ffmpeg`, run MiniFAS per frame, aggregate the scores
(e.g. median + minimum consistency), and independently validate the
server-issued randomized action challenge (head turn detected from YuNet
landmarks). Document this as multi-frame PAD rather than native temporal PAD,
and revisit a licensed temporal model or hosted liveness provider later.

Before launch: get legal review of training-data provenance (CelebA-Spoof),
NDPA consent/retention/delete copy, and calibrate thresholds on consented
test data (genuine repeats, devices, lighting, glasses, printed/screen spoofs,
replayed video, multiple faces).

## Download

```bash
./scripts/download_face_models.sh   # writes ./models, verifies sha256
```

Files (gitignored, never committed):

| File | SHA-256 |
|---|---|
| `models/face_detection_yunet_2026may.onnx` | `ebafce4e3c118d6554634be5c27ab333b4c047a9a8c3faf1d7cf93101c22f0f0` |
| `models/face_recognition_sface_2021dec.onnx` | `0ba9fbfa01b5270c96627c4ef784da859931e02f04419c829e83484087c34e79` |
| `models/best_model_quantized.onnx` | `fde20585635cae62ed1d41796f76b6f8bc4b92cd91ec1cf0f1bc6485d2d587a9` |

The OpenCV Zoo weights are stored in Git LFS. If `media.githubusercontent.com`
is unreachable on your network, clone with `git lfs` or set `FACE_MODELS_BASE`
in the script to a mirror.

## Engine status

`cmd/face` runs the **`onnx` engine** when built with `-tags onnx` (the default
in `Dockerfile.face` / compose) and `FACE_ONNXRUNTIME_LIB` points at
`libonnxruntime` (v1.32.0). It extracts frames with `ffmpeg` (~3 fps, max 480
px), runs YuNet → aligns 5 landmarks to the 112×112 ArcFace template → SFace
embedding (128-d, averaged over the 3 best frames), runs MiniFAS per frame
(median sigmoid(real − spoof) as liveness), and derives head-turn actions from
landmark yaw (straight ≤ 0.18; turn ≥ 0.30, straight must precede the turn).

The deterministic **`dev` engine** remains for environments without models:
`FACE_ENGINE=dev` accepts any non-empty video and always matches. It is refused
when `APP_ENV=production`.

Typical local setup:

```bash
./scripts/download_face_models.sh     # populates ./models (gitignored)
docker compose up -d --build          # face service runs onnx on :8082
```

Build/run the face binary directly on macOS/Linux:

```bash
CGO_ENABLED=1 go build -tags onnx -o bin/face ./cmd/face
FACE_ENGINE=onnx FACE_ONNXRUNTIME_LIB=/path/to/libonnxruntime.dylib \
  FACE_MODELS_DIR=./models FACE_FFMPEG_BIN=ffmpeg ./bin/face
```

Without `-tags onnx` the binary is API-compatible but `FACE_ENGINE=onnx`
returns a "built without ONNX support" error.
