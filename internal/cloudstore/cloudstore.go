// Package cloudstore holds the thin AWS clients shared by the Lambda functions:
// S3 for object storage (upload + processed buckets) and DynamoDB for job
// metadata. Keeping this in one place means the three handlers stay tiny.
package cloudstore

import (
	"bytes"
	"context"
	"io"
	"os"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	awsconfig "github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/feature/dynamodb/attributevalue"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb"
	ddbtypes "github.com/aws/aws-sdk-go-v2/service/dynamodb/types"
	"github.com/aws/aws-sdk-go-v2/service/s3"
)

// Clients bundles the AWS service clients plus the resource names read from env.
type Clients struct {
	S3      *s3.Client
	Presign *s3.PresignClient
	DDB     *dynamodb.Client
	Bucket  string // single bucket; uploads/ and processed/ are key prefixes
	Table   string // DynamoDB table name for job records
}

// New builds clients from the default credential chain and env config.
// Env: BUCKET, TABLE, and (for LocalStack) AWS_ENDPOINT_URL.
func New(ctx context.Context) (*Clients, error) {
	cfg, err := awsconfig.LoadDefaultConfig(ctx)
	if err != nil {
		return nil, err
	}
	var s3opts []func(*s3.Options)
	if ep := os.Getenv("AWS_ENDPOINT_URL"); ep != "" {
		// LocalStack / custom endpoint: path-style addressing.
		s3opts = append(s3opts, func(o *s3.Options) {
			o.BaseEndpoint = aws.String(ep)
			o.UsePathStyle = true
		})
	}
	sc := s3.NewFromConfig(cfg, s3opts...)
	return &Clients{
		S3:      sc,
		Presign: s3.NewPresignClient(sc),
		DDB:     dynamodb.NewFromConfig(cfg),
		Bucket:  os.Getenv("BUCKET"),
		Table:   os.Getenv("TABLE"),
	}, nil
}

// PresignPut returns a URL the browser can PUT the raw image to, with the rule
// and job id attached as object metadata so the process Lambda can read them.
func (c *Clients) PresignPut(ctx context.Context, key, contentType string, meta map[string]string, ttl time.Duration) (string, error) {
	req, err := c.Presign.PresignPutObject(ctx, &s3.PutObjectInput{
		Bucket:      aws.String(c.Bucket),
		Key:         aws.String(key),
		ContentType: aws.String(contentType),
		Metadata:    meta,
	}, s3.WithPresignExpires(ttl))
	if err != nil {
		return "", err
	}
	return req.URL, nil
}

// PresignGet returns a time-limited download URL for a processed object.
func (c *Clients) PresignGet(ctx context.Context, key string, ttl time.Duration) (string, error) {
	req, err := c.Presign.PresignGetObject(ctx, &s3.GetObjectInput{
		Bucket: aws.String(c.Bucket),
		Key:    aws.String(key),
	}, s3.WithPresignExpires(ttl))
	if err != nil {
		return "", err
	}
	return req.URL, nil
}

// GetObject downloads an object's bytes and its user metadata.
func (c *Clients) GetObject(ctx context.Context, key string) ([]byte, map[string]string, error) {
	out, err := c.S3.GetObject(ctx, &s3.GetObjectInput{
		Bucket: aws.String(c.Bucket),
		Key:    aws.String(key),
	})
	if err != nil {
		return nil, nil, err
	}
	defer out.Body.Close()
	data, err := io.ReadAll(out.Body)
	if err != nil {
		return nil, nil, err
	}
	return data, out.Metadata, nil
}

// PutObject stores processed bytes.
func (c *Clients) PutObject(ctx context.Context, key, contentType string, data []byte) error {
	_, err := c.S3.PutObject(ctx, &s3.PutObjectInput{
		Bucket:      aws.String(c.Bucket),
		Key:         aws.String(key),
		ContentType: aws.String(contentType),
		Body:        bytes.NewReader(data),
	})
	return err
}

// Job is the metadata record stored in DynamoDB.
type Job struct {
	JobID        string `dynamodbav:"jobId" json:"jobId"`
	Status       string `dynamodbav:"status" json:"status"`
	FileName     string `dynamodbav:"fileName" json:"fileName"`
	Rule         string `dynamodbav:"rule" json:"rule"`
	AutoRule     bool   `dynamodbav:"autoRule" json:"autoRule"`
	Class        string `dynamodbav:"class,omitempty" json:"class,omitempty"`
	ClassReason  string `dynamodbav:"classReason,omitempty" json:"classReason,omitempty"`
	OutputKey    string `dynamodbav:"outputKey,omitempty" json:"outputKey,omitempty"`
	OutputWidth  int    `dynamodbav:"outputWidth,omitempty" json:"outputWidth,omitempty"`
	OutputHeight int    `dynamodbav:"outputHeight,omitempty" json:"outputHeight,omitempty"`
	OutputBytes  int    `dynamodbav:"outputBytes,omitempty" json:"outputBytes,omitempty"`
	OutputFormat string `dynamodbav:"outputFormat,omitempty" json:"outputFormat,omitempty"`
	AllPassed    bool   `dynamodbav:"allPassed" json:"allPassed"`
	Error        string `dynamodbav:"error,omitempty" json:"error,omitempty"`
	UpdatedAt    string `dynamodbav:"updatedAt" json:"updatedAt"`
}

// PutJob upserts a job record.
func (c *Clients) PutJob(ctx context.Context, j Job) error {
	j.UpdatedAt = time.Now().UTC().Format(time.RFC3339)
	item, err := attributevalue.MarshalMap(j)
	if err != nil {
		return err
	}
	_, err = c.DDB.PutItem(ctx, &dynamodb.PutItemInput{
		TableName: aws.String(c.Table),
		Item:      item,
	})
	return err
}

// GetJob reads a job record by id.
func (c *Clients) GetJob(ctx context.Context, jobID string) (Job, bool, error) {
	out, err := c.DDB.GetItem(ctx, &dynamodb.GetItemInput{
		TableName: aws.String(c.Table),
		Key: map[string]ddbtypes.AttributeValue{
			"jobId": &ddbtypes.AttributeValueMemberS{Value: jobID},
		},
	})
	if err != nil {
		return Job{}, false, err
	}
	if out.Item == nil {
		return Job{}, false, nil
	}
	var j Job
	if err := attributevalue.UnmarshalMap(out.Item, &j); err != nil {
		return Job{}, false, err
	}
	return j, true, nil
}
