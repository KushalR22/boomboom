#!/usr/bin/env bash
# One-time: add the AWS SDK + Lambda dependencies needed to BUILD and DEPLOY the
# cloud functions. Run from the repo root (the boomboompaste module root).
#
# The LOCAL demo (serverless/local) does NOT need any of these — it builds with
# just the standard library and the existing image deps. Only run this when you
# want to deploy to AWS (or LocalStack), or run `go vet ./serverless/...`.
set -euo pipefail
cd "$(dirname "$0")/.."   # -> repo root

go get github.com/aws/aws-lambda-go@latest
go get github.com/aws/aws-sdk-go-v2@latest
go get github.com/aws/aws-sdk-go-v2/config@latest
go get github.com/aws/aws-sdk-go-v2/service/s3@latest
go get github.com/aws/aws-sdk-go-v2/service/dynamodb@latest
go get github.com/aws/aws-sdk-go-v2/feature/dynamodb/attributevalue@latest

# Only needed if you build the optional Rekognition classifier (-tags rekognition):
go get github.com/aws/aws-sdk-go-v2/service/rekognition@latest

go mod tidy
echo "Done. Now: cd serverless && make build   (or: sam build && sam deploy --guided)"
