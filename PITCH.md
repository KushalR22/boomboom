# BoomBoomPaste — Judge Pack

## 30-second pitch

Government portals, exam forms and job sites reject uploads over pixel and
file-size rules like *"200×230, JPG, 20–50 KB."* BoomBoomPaste takes any image
and returns a file that **exactly** matches those rules — cropped to the right
dimensions, compressed into the right KB range, in the right format, verified
before you download.

We built **one image engine and deploy it two ways**: a **privacy-first desktop
app** that runs on your own GPU (nothing leaves your machine), and a
**serverless cloud pipeline** (S3 + Lambda + DynamoDB) for scale and automation.
In the cloud, a **classify stage auto-detects the document type and picks the
rule for you** — drop a face photo, get a passport-ready file; drop a signature,
get a signature-ready file.

## Why this fits "Serverless image-processing pipeline (upload, resize, classify, store)"

| Stage | Us |
|---|---|
| Upload | Presigned S3 PUT — image goes **straight to S3**, never through a server |
| Classify | Detect portrait / signature / document → **auto-select the conformance rule** |
| Resize | Shared Go engine: exact crop + **binary-search compression to hit the KB range** + verify |
| Store | Processed file → S3, metadata + pass/fail checks → DynamoDB |

Fully managed, scales to zero, pay-per-image. One `template.yaml` (IaC), one CI
pipeline (GitHub Actions).

## 3-minute live demo script

1. **The pain (20s).** Show a portal's rule: *"200×230, 20–50 KB, JPG."* "Most
   people's photo never matches, so they bounce between resizer sites and still
   get rejected."
2. **Local emulator (60s).** `cd serverless/local && go run .` → open
   `localhost:8080`. Drag a **face photo**, leave the rule box **blank**.
   - Point at the live stage log: **upload → classify → resize → store**.
   - "It classified this as a *portrait* and auto-applied `200×230 20-50kb jpg`."
   - Show the green **ALL CHECKS PASS** with `200×230 · 34 KB · JPG`, download.
3. **Show it generalises (30s).** Drag a **signature** image, blank rule →
   auto-detected as *signature* → `140×60 10-20kb`. Same pipeline, different rule,
   chosen automatically.
4. **It's real serverless (40s).** Open `template.yaml` and `ARCHITECTURE.md`.
   "The same engine is an AWS Lambda triggered by S3 ObjectCreated; here's the
   IaC and the CI/CD that deploys it. The local emulator you just saw runs the
   identical `internal/pipeline` code."
5. **The differentiator (20s).** "Other resizers shrink *then* accept the
   blur. We **upscale with Real-ESRGAN first, then shrink**, so the small file
   stays sharp — on the desktop that runs on your own GPU, free and offline."

## Anticipated judge questions — and answers

**"A desktop app isn't serverless — why is this in the cloud track?"**
> The deliverable is a serverless pipeline (S3 + Lambda + DynamoDB + API Gateway,
> IaC + CI/CD) that does upload→classify→resize→store. The desktop app is a
> *second runtime* of the same engine — it shows the architecture decision of
> running each workload where it belongs. We can demo the cloud pipeline on
> LocalStack right now.

**"Is the classification real ML or a trick?"**
> The default classifier is a fast, explainable heuristic (aspect ratio, colour,
> ink density) so it runs in a cold Lambda with no external calls. We also ship
> an **AWS Rekognition** backend (`-tags rekognition`, `CLASSIFIER=rekognition`)
> that uses DetectFaces / DetectLabels. Either way, the class **drives the
> resize rule** — that's the point.

**"Why serverless instead of a container/VM?"**
> Load is spiky (portal season). Lambda scales to zero between uploads and fans
> out on a rush; we pay per image. No servers to patch, the whole stack is one
> SAM template, and an S3 lifecycle rule auto-deletes images after a day.

**"What's the hard part / what are you proud of?"**
> Hitting an **exact KB range without wrecking quality**: binary search over
> JPEG/WebP quality, plus upscaling *before* downsampling. And verifying the
> output against the rules so the user knows it'll be accepted before they
> upload.

**"What breaks at scale / limitations?"**
> No GPU on Lambda, so the cloud path skips Upscayl (quality still good via
> Catmull-Rom). Lambda's /tmp and payload limits cap very large images; a
> production version would stream to S3 multipart. Scope is images only, by
> design.

## One-liner for the slide

> **One engine, two runtimes.** Drop any image, get exactly what the portal
> wants — classified, resized, verified — on your GPU for privacy, or serverless
> for scale.
