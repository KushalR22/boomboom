// Lambda: result
//
// Stage 5 (read side). The browser polls GET /results/{jobId}; we read the job
// record from DynamoDB and, when it is done, attach a presigned download URL for
// the processed object in S3.
package main

import (
	"context"
	"encoding/json"
	"time"

	"github.com/aws/aws-lambda-go/events"
	"github.com/aws/aws-lambda-go/lambda"

	"boomboompaste/serverless/internal/cloudstore"
)

var clients *cloudstore.Clients

type result struct {
	cloudstore.Job
	DownloadURL string `json:"downloadUrl,omitempty"`
}

func handler(ctx context.Context, req events.APIGatewayV2HTTPRequest) (events.APIGatewayV2HTTPResponse, error) {
	jobID := req.PathParameters["jobId"]
	if jobID == "" {
		return reply(400, map[string]string{"error": "missing jobId"})
	}

	job, ok, err := clients.GetJob(ctx, jobID)
	if err != nil {
		return reply(500, map[string]string{"error": err.Error()})
	}
	if !ok {
		return reply(404, map[string]string{"error": "unknown job"})
	}

	out := result{Job: job}
	if job.Status == "done" && job.OutputKey != "" {
		if url, err := clients.PresignGet(ctx, job.OutputKey, 15*time.Minute); err == nil {
			out.DownloadURL = url
		}
	}
	return reply(200, out)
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
