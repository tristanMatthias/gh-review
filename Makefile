.PHONY: build test fuzz cover lint vuln fmt tidy check docs screenshots site demo

build:
	go build -trimpath -o gh-review .

test:
	go test -race ./...

fuzz:
	go test -run='^$$' -fuzz=FuzzNewer -fuzztime=30s ./internal/update
	go test -run='^$$' -fuzz=FuzzFindSum -fuzztime=30s ./internal/update

cover:
	go test -coverpkg=./... -coverprofile=coverage.out ./...
	go tool cover -html=coverage.out

lint:
	golangci-lint run ./...

vuln:
	go run golang.org/x/vuln/cmd/govulncheck@latest ./...

fmt:
	golangci-lint fmt ./...

tidy:
	go mod tidy

# Everything CI runs.
check: tidy lint test vuln

# The docs: a screenshot of every state tagged with a Shot in the code, taken
# against the simulated GitHub, and a page per feature package built from its
# doc.md and Doc tags. CI fails if docs/ is stale.
FREEZE_VERSION := v0.2.2
docs:
	GOBIN=$(CURDIR)/bin go install github.com/charmbracelet/freeze@$(FREEZE_VERSION)
	PATH="$(CURDIR)/bin:$$PATH" go run ./internal/tools/docs -out docs

screenshots: docs

# The website, from docs/ (Tokyo Night). Published to GitHub Pages from main.
site: docs
	go run ./internal/tools/site -docs docs -out _site

# The demo video (docs/demo.gif), recorded with https://github.com/charmbracelet/vhs.
demo:
	go build -o bin/gh-review .
	vhs docs/demo.tape
