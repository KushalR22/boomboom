# Build the Go Lambda functions as AWS Lambda custom-runtime binaries.
# `sam build` calls the build-<Resource> targets via BuildMethod: makefile.
# You can also run `make build` locally to produce ./build/<fn>/bootstrap.

GOOS   := linux
GOARCH := arm64
# Module root is the parent repo (serverless/ is part of the boomboompaste module).
ROOT   := ..
LDFLAGS := -s -w

.PHONY: build clean local localstack-up localstack-down

build: build-presign build-process build-result

build-presign:
	cd $(ROOT) && GOOS=$(GOOS) GOARCH=$(GOARCH) CGO_ENABLED=0 \
		go build -tags lambda.norpc -ldflags "$(LDFLAGS)" \
		-o serverless/build/presign/bootstrap ./serverless/functions/presign

build-process:
	cd $(ROOT) && GOOS=$(GOOS) GOARCH=$(GOARCH) CGO_ENABLED=0 \
		go build -tags lambda.norpc -ldflags "$(LDFLAGS)" \
		-o serverless/build/process/bootstrap ./serverless/functions/process

build-result:
	cd $(ROOT) && GOOS=$(GOOS) GOARCH=$(GOARCH) CGO_ENABLED=0 \
		go build -tags lambda.norpc -ldflags "$(LDFLAGS)" \
		-o serverless/build/result/bootstrap ./serverless/functions/result

# --- SAM build hooks (ARTIFACTS_DIR is provided by `sam build`) ---
build-PresignFunction:
	cd $(ROOT) && GOOS=$(GOOS) GOARCH=$(GOARCH) CGO_ENABLED=0 \
		go build -tags lambda.norpc -ldflags "$(LDFLAGS)" \
		-o $(ARTIFACTS_DIR)/bootstrap ./serverless/functions/presign

build-ProcessFunction:
	cd $(ROOT) && GOOS=$(GOOS) GOARCH=$(GOARCH) CGO_ENABLED=0 \
		go build -tags lambda.norpc -ldflags "$(LDFLAGS)" \
		-o $(ARTIFACTS_DIR)/bootstrap ./serverless/functions/process

build-ResultFunction:
	cd $(ROOT) && GOOS=$(GOOS) GOARCH=$(GOARCH) CGO_ENABLED=0 \
		go build -tags lambda.norpc -ldflags "$(LDFLAGS)" \
		-o $(ARTIFACTS_DIR)/bootstrap ./serverless/functions/result

# --- Zero-cost local demo (no AWS) ---
local:
	cd $(ROOT)/serverless/local && go run .

clean:
	rm -rf build
