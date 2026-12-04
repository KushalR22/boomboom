// Lambda: process
//
// Stages 2-4 of the pipeline, triggered by an S3 ObjectCreated event on
// uploads/*. For each uploaded object we:
//
//  2. classify  - if no rule was supplied, detect the document type and
//     auto-select the matching conformance rule.
//  3. resize    - run the SHARED boomboompaste/internal/pipeline engine
//     (same code as the desktop app) to produce a file that
//     exactly matches the rule's dimensions / size / format.
//  4. store     - write the processed file to processed/<jobId>.<ext> and
//     update the job record in DynamoDB.
//
// There is no GPU on Lambda, so the pipeline runs with a nil upscaler and
// skips the Upscayl step gracefully; everything else is identical.
package main

import (
	"context"
	"fmt"
	"path"
	"strings"

	"github.com/aws/aws-lambda-go/events"
	"github.com/aws/aws-lambda-go/lambda"

	"boomboompaste/internal/pipeline"
	"boomboompaste/serverless/internal/classify"
	"boomboompaste/serverless/internal/cloudstore"
)

var (
	clients *cloudstore.Clients
	proc    *pipeline.Processor
)

func handler(ctx context.Context, ev events.S3Event) error {
	for _, rec := range ev.Records {
		key := rec.S3.Object.Key
		if !strings.HasPrefix(key, "uploads/") {
			continue
		}
		if err := processOne(ctx, key); err != nil {
			// Log and continue; one bad object should not fail the batch.
			fmt.Printf("process %s: %v\n", key, err)
		}
	}
	return nil
}

func processOne(ctx context.Context, key string) error {
	data, meta, err := clients.GetObject(ctx, key)
	if err != nil {
		return fmt.Errorf("get object: %w", err)
	}

	jobID := meta["jobid"]
	if jobID == "" {
		// Fall back to deriving it from the key: uploads/<jobId>/<file>.
		parts := strings.Split(key, "/")
		if len(parts) >= 2 {
			jobID = parts[1]
		}
	}
	fileName := path.Base(key)
	rule := strings.TrimSpace(meta["rule"])

	job := cloudstore.Job{
		JobID:    jobID,
		Status:   "processing",
		FileName: fileName,
		Rule:     rule,
	}

	// --- Stage 2: classify (only when the caller gave no rule) ---
	if rule == "" {
		if cls, cerr := classify.Heuristic(data); cerr == nil {
			rule = cls.Rule
			job.AutoRule = true
			job.Class = string(cls.Class)
			job.ClassReason = cls.Reason
		} else {
			rule = "512x512 <=200kb webp"
		}
		job.Rule = rule
	}

	// --- Stage 3: resize (shared engine) ---
	res, perr := proc.Process(ctx, pipeline.Request{
		InputBytes: data,
		FileName:   fileName,
		RuleText:   rule,
	})
	if perr != nil {
		job.Status = "error"
		job.Error = perr.Error()
		_ = clients.PutJob(ctx, job)
		return fmt.Errorf("pipeline: %w", perr)
	}

	// --- Stage 4: store ---
	outKey := fmt.Sprintf("processed/%s.%s", jobID, res.OutputFormat)
	if err := clients.PutObject(ctx, outKey, contentType(res.OutputFormat), res.EncodedBytes); err != nil {
		job.Status = "error"
		job.Error = "store: " + err.Error()
		_ = clients.PutJob(ctx, job)
		return fmt.Errorf("put processed: %w", err)
	}

	job.Status = "done"
	job.OutputKey = outKey
	job.OutputWidth = res.OutputWidth
	job.OutputHeight = res.OutputHeight
	job.OutputBytes = res.OutputBytes
	job.OutputFormat = res.OutputFormat
	job.AllPassed = res.AllPassed
	return clients.PutJob(ctx, job)
}

func contentType(format string) string {
	switch strings.ToLower(format) {
	case "jpg", "jpeg":
		return "image/jpeg"
	case "png":
		return "image/png"
	case "webp":
		return "image/webp"
	default:
		return "application/octet-stream"
	}
}

func main() {
	ctx := context.Background()
	c, err := cloudstore.New(ctx)
	if err != nil {
		panic(err)
	}
	clients = c
	// nil upscaler -> no GPU on Lambda; pipeline skips Upscayl and still
	// produces a fully compliant file. /tmp is the only writable dir on Lambda.
	proc = pipeline.NewProcessor(nil, "/tmp")
	lambda.Start(handler)
}
