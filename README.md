# BoomBoomPaste — Serverless Image-Processing Pipeline

> Competition track: **Cloud Computing & DevOps → "Serverless image-processing pipeline (upload, resize, classify, store)"**

This folder is the **cloud runtime** of BoomBoomPaste. It satisfies the brief's
four stages end-to-end **— upload → classify → resize → store —** on fully
managed, serverless AWS infrastructure, with **no servers to run** and
**pay-per-use** billing.

The headline idea:

> **One engine, two runtimes.** The desktop app (the rest of this repo) and this
> serverless pipeline share the **exact same Go image engine**
> (`internal/pipeline`, `internal/rules`). We deploy that one engine where each
> job belongs: on the **edge/device** for privacy, and in the **cloud** for
> scale and automation.

And the idea that makes *classify* matter:

> **Classification drives the resize.** If the caller doesn't say what the image
> is for, the pipeline detects the document type (portrait photo, signature,
> document/ID) and **auto-selects the matching conformance rule** — e.g. a face
> photo becomes `200x230 20-50 KB JPG` automatically. Classification isn't a
> checkbox; it chooses the processing.

---

## How it maps to the brief

| Brief stage | What we do | Where |
|---|---|---|
| **Upload** | Browser gets a **presigned S3 URL** and uploads the image **directly to S3** — bytes never pass through a server | `functions/presign` + API Gateway |
| **Classify** | Detect document type → **auto-pick the resize rule** (heuristic by default; AWS Rekognition optional) | `internal/classify` |
| **Resize** | Run the **shared `internal/pipeline` engine**: crop to exact dimensions, binary-search compression to hit the exact KB range, verify | `functions/process` |
| **Store** | Processed file → **S3** (`processed/`), job metadata + checks → **DynamoDB** | `functions/process` |
| **(Result)** | Poll job status, get a **presigned download URL** | `functions/result` |

Event flow: `API Gateway → S3 (presigned PUT) → S3 ObjectCreated event → Lambda (classify+resize+store) → S3 + DynamoDB → API Gateway (result)`.

See [`ARCHITECTURE.md`](ARCHITECTURE.md) for the diagram.

---

## Three ways to run it

### 1. Local emulator — **zero cost, no AWS account** (use this for the demo)

Runs the whole pipeline in one process and **logs each cloud stage** so judges
watch upload → classify → resize → store happen live. Uses the same engine.

```bash
cd serverless/local
go run .
# open http://localhost:8080  → drag an image, leave the rule blank to see auto-classify
```

### 2. LocalStack — **real Lambda/S3/DynamoDB locally, still free**

Proves the Lambdas and IaC work against AWS APIs without a bill.

```bash
cd serverless
docker compose -f docker-compose.localstack.yml up -d
samlocal build && samlocal deploy --guided   # aws-sam-cli-local (samlocal)
```

### 3. Real AWS — **one command**

```bash
cd serverless
sam build          # cross-compiles the Go lambdas (see Makefile)
sam deploy --guided
```

`sam deploy` prints the API URL. Point `web/index.html` at it (swap the
`/api/upload` fetch for `POST {ApiUrl}/uploads` → presigned PUT → poll
`GET {ApiUrl}/results/{jobId}`), or just use the local emulator for the demo.

---

## Why serverless is the *right* choice here (say this to judges)

- **Spiky, event-driven load.** Portal-season traffic is bursty. Lambda scales
  to zero between uploads and fans out automatically on a rush — you pay only
  per image processed.
- **No ops.** No EC2 to patch, no autoscaling groups. The whole stack is one
  `template.yaml` (Infrastructure-as-Code) deployed by one CI pipeline.
- **Privacy by design.** The S3 lifecycle rule **auto-deletes** raw and
  processed images after 1 day; images are uploaded straight to S3 with
  presigned URLs and never sit on a server we manage.
- **Cost.** Idle cost ≈ **$0**. At AWS free-tier limits a college's worth of
  uploads is effectively free.

## DevOps story

- **IaC:** `template.yaml` (AWS SAM) defines every resource — bucket, table,
  three functions, HTTP API, IAM, lifecycle rules.
- **CI/CD:** `.github/workflows/deploy.yml` builds + vets + tests on every PR and
  deploys on merge to `main` (via GitHub OIDC — no long-lived keys).
- **Reproducible builds:** `Makefile` cross-compiles the Go lambdas to
  `provided.al2023` arm64 custom-runtime binaries.

---

## Layout

```
serverless/
├── template.yaml                 # AWS SAM — the whole stack (IaC)
├── Makefile                      # builds lambdas / runs local demo
├── docker-compose.localstack.yml # free local AWS
├── functions/
│   ├── presign/   # Stage 1: presigned upload URL (HTTP API)
│   ├── process/   # Stages 2-4: classify + resize + store (S3-triggered)
│   └── result/    # Stage 5: status + presigned download (HTTP API)
├── internal/
│   ├── classify/  # document-type classifier -> picks the rule
│   └── cloudstore/# shared S3 + DynamoDB helpers
├── local/         # zero-cost local emulator of the whole pipeline
├── web/           # drag-drop demo UI
└── .github/workflows/deploy.yml  # CI/CD
```

> The lambdas import `boomboompaste/internal/pipeline` and
> `boomboompaste/internal/rules` from the parent module — **same engine as the
> desktop app.** On Lambda there's no GPU, so the pipeline runs with a nil
> upscaler and simply skips the Upscayl step; every other stage is identical.
