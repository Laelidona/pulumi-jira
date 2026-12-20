PROVIDER := pulumi-resource-jira
VERSION  ?= 0.0.1-dev
LDFLAGS  := -X github.com/Laelidona/pulumi-jira/provider.Version=$(VERSION)

.PHONY: acceptance build test lint schema sdk clean

build:
	go build -ldflags "$(LDFLAGS)" -o bin/$(PROVIDER) ./cmd/$(PROVIDER)

test:
	go test -race ./...

lint:
	go vet ./...
	test -z "$$(gofmt -l .)"

schema: build
	pulumi package get-schema ./bin/$(PROVIDER) > schema.json

sdk: build
	rm -rf sdk/python
	pulumi package gen-sdk ./bin/$(PROVIDER) --language python --out sdk

clean:
	rm -rf bin dist schema.json

# Real API tests against a TEST site; needs JIRA_* env (see scripts/test-account-check.sh).
acceptance:
	go test -tags acceptance -count=1 -run TestAcceptance -v ./provider/
