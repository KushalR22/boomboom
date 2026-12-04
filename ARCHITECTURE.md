# Architecture

## Serverless pipeline (cloud runtime)

```mermaid
flowchart LR
    U[Browser / Portal] -->|1 POST /uploads| APIG[API Gateway HTTP API]
    APIG --> PRE[Lambda: presign]
    PRE -->|job record pending| DDB[(DynamoDB\njob metadata)]
    PRE -->|presigned PUT URL| U
    U -->|2 PUT image bytes directly| S3U[S3 uploads/]
    S3U -->|3 ObjectCreated event| PROC[Lambda: process]
    PROC -->|classify → pick rule| PROC
    PROC -->|resize: shared engine| PROC
    PROC -->|4 store processed file| S3P[S3 processed/]
    PROC -->|update status + checks| DDB
    U -->|5 GET /results/:id| APIG
    APIG --> RES[Lambda: result]
    RES --> DDB
    RES -->|presigned download URL| U

    subgraph SharedEngine[shared Go engine - internal/pipeline + internal/rules]
      PROC
    end
```

**Key point for judges:** the box labelled *shared engine* is the **same code**
that powers the desktop app. We did not reimplement resizing in the cloud — we
redeployed the identical engine as a Lambda.

## One engine, two runtimes

```mermaid
flowchart TB
    ENG[internal/pipeline + internal/rules\nrule parse → crop/resize → KB-target → verify]
    ENG --> DESK[Desktop runtime\nWebView2 UI + Upscayl GPU\nprivacy / offline / zero upload]
    ENG --> CLOUD[Serverless runtime\nS3 + Lambda + DynamoDB\nscale / automation / batch]
```

| | Desktop runtime | Serverless runtime |
|---|---|---|
| Entry | drag / paste / clipboard | presigned S3 upload |
| Upscale | **Upscayl (Real-ESRGAN, GPU)** | skipped (no GPU) — graceful |
| Resize engine | `internal/pipeline` | **same** `internal/pipeline` |
| Classify→rule | manual or preset | **auto** (classify stage) |
| Output | clipboard, instant | S3 + presigned download |
| Best for | one personal file, privacy | portals, batch, integration |

## Request lifecycle (sequence)

```mermaid
sequenceDiagram
    participant B as Browser
    participant A as API Gateway
    participant P as presign λ
    participant S as S3
    participant Q as process λ
    participant D as DynamoDB
    participant R as result λ
    B->>A: POST /uploads {fileName, rule?}
    A->>P: invoke
    P->>D: put job (pending)
    P-->>B: presigned PUT url + jobId
    B->>S: PUT image bytes (direct)
    S-->>Q: ObjectCreated(uploads/…)
    Q->>S: GetObject(bytes + metadata)
    Q->>Q: classify → rule (if none)
    Q->>Q: resize via shared engine
    Q->>S: PutObject(processed/jobId.ext)
    Q->>D: put job (done + checks)
    loop until done
      B->>A: GET /results/{jobId}
      A->>R: invoke
      R->>D: get job
      R-->>B: status (+ presigned download when done)
    end
```
