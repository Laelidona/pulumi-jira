PROVIDER := pulumi-resource-jira
VERSION  ?= 0.0.1-dev
LDFLAGS  := -X github.com/Laelidona/pulumi-jira/provider.Version=$(VERSION)

.PHONY: acceptance build test lint schema sdk clean dist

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

# Release archives, named as Pulumi downloads them from a GitHub release
# (pluginDownloadURL github://api.github.com/Laelidona/pulumi-jira).
PLATFORMS := linux/amd64 linux/arm64 darwin/amd64 darwin/arm64 windows/amd64 windows/arm64
dist:
	rm -rf dist
	mkdir -p dist
	set -e; for p in $(PLATFORMS); do \
	  os=$${p%/*}; arch=$${p#*/}; ext=; [ $$os = windows ] && ext=.exe; \
	  dir=dist/$$os-$$arch; mkdir -p $$dir; \
	  CGO_ENABLED=0 GOOS=$$os GOARCH=$$arch go build -trimpath -ldflags "-s -w $(LDFLAGS)" -o $$dir/$(PROVIDER)$$ext ./cmd/$(PROVIDER); \
	  cp LICENSE README.md CHANGELOG.md $$dir/; \
	  tar -czf dist/$(PROVIDER)-v$(VERSION)-$$os-$$arch.tar.gz -C $$dir $(PROVIDER)$$ext LICENSE README.md CHANGELOG.md; \
	done
	cd dist && shasum -a 256 *.tar.gz > checksums.txt

# Real API tests against a TEST site; needs JIRA_* env (see scripts/test-account-check.sh).
acceptance:
	go test -tags acceptance -count=1 -run TestAcceptance -v ./provider/
