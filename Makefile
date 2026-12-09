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

# The docs live in the code: every feature package's README.md and
# screenshots/ are generated from its Doc tags by crawling the app against
# the simulated GitHub. CI fails if they're stale.
FREEZE_VERSION := v0.2.2
docs:
	GOBIN=$(CURDIR)/bin go install github.com/charmbracelet/freeze@$(FREEZE_VERSION)
	PATH="$(CURDIR)/bin:$$PATH" go run ./internal/tools/docs

screenshots: docs

# The website (Tokyo Night), with an animation of every feature. Published to
# GitHub Pages from main.
site:
	GOBIN=$(CURDIR)/bin go install github.com/charmbracelet/freeze@$(FREEZE_VERSION)
	PATH="$(CURDIR)/bin:$$PATH" go run ./internal/tools/docs -anim _anim
	go run ./internal/tools/site -anim _anim -out _site

# The demo video (docs/demo.gif), recorded with https://github.com/charmbracelet/vhs.
demo:
	go build -o bin/gh-review .
	vhs docs/demo.tape
