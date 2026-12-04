// Lambda: presign
//
// Stage 1 of the pipeline (API Gateway). The browser POSTs {fileName, rule?};
// we mint a job id, create a DynamoDB record in "pending", and return a
// presigned S3 PUT URL so the image is uploaded DIRECTLY to S3 (the bytes never
// pass through Lambda). The rule and job id ride along as S3 object metadata,
// which the "process" Lambda reads when S3 fires the ObjectCreated event.
package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/aws/aws-lambda-go/events"
	"github.com/aws/aws-lambda-go/lambda"

	"boomboompaste/serverless/internal/cloudstore"
)

type request struct {
	FileName    string `json:"fileName"`
	Rule        string `json:"rule"`
	ContentType string `json:"contentType"`
}

type response struct {
	JobID     string `json:"jobId"`
	UploadURL string `json:"uploadUrl"`
	Key       string `json:"key"`
	Rule      string `json:"rule"`
	Expires   int    `json:"expiresSeconds"`
}

var clients *cloudstore.Clients

func handler(ctx context.Context, req events.APIGatewayV2HTTPRequest) (events.APIGatewayV2HTTPResponse, error) {
	var in request
	if err := json.Unmarshal([]byte(req.Body), &in); err != nil {
		return reply(400, map[string]string{"error": "invalid json body"})
	}
	if strings.TrimSpace(in.FileName) == "" {
		in.FileName = "upload.png"
	}
	if strings.TrimSpace(in.ContentType) == "" {
		in.ContentType = "application/octet-stream"
	}

	jobID := "job_" + randHex(8)
	key := fmt.Sprintf("uploads/%s/%s", jobID, safeName(in.FileName))

	// Record the job up front so the result endpoint can report "pending".
	if err := clients.PutJob(ctx, cloudstore.Job{
		JobID:    jobID,
		Status:   "pending",
		FileName: in.FileName,
		Rule:     in.Rule,
	}); err != nil {
		return reply(500, map[string]string{"error": "could not create job: " + err.Error()})
	}

	meta := map[string]string{"jobid": jobID, "rule": in.Rule}
	url, err := clients.PresignPut(ctx, key, in.ContentType, meta, 10*time.Minute)
	if err != nil {
		return reply(500, map[string]string{"error": "presign failed: " + err.Error()})
	}

	return reply(200, response{
		JobID: jobID, UploadURL: url, Key: key, Rule: in.Rule, Expires: 600,
	})
}

func main() {
	ctx := context.Background()
	c, err := cloudstore.New(ctx)
	if err != nil {
		panic(err)
	}
	clients = c
	lambda.Start(handler)
}

func reply(code int, v any) (events.APIGatewayV2HTTPResponse, error) {
	b, _ := json.Marshal(v)
	return events.APIGatewayV2HTTPResponse{
		StatusCode: code,
		Headers: map[string]string{
			"Content-Type":                "application/json",
			"Access-Control-Allow-Origin": "*",
		},
		Body: string(b),
	}, nil
}

func randHex(n int) string {
	b := make([]byte, n)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

func safeName(n string) string {
	n = strings.ReplaceAll(n, "/", "_")
	n = strings.ReplaceAll(n, " ", "_")
	if n == "" {
		return "upload.png"
	}
	return n
}
