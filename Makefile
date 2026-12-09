.PHONY: build test fuzz cover lint vuln fmt tidy check screenshots demo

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

# Screenshots of every state tagged with a Shot in the code, taken against
# the simulated GitHub. CI fails if these are stale.
FREEZE_VERSION := v0.2.2
screenshots:
	GOBIN=$(CURDIR)/bin go install github.com/charmbracelet/freeze@$(FREEZE_VERSION)
	PATH="$(CURDIR)/bin:$$PATH" go run ./internal/tools/shots -out docs/screenshots

# The demo video (docs/demo.gif), recorded with https://github.com/charmbracelet/vhs.
demo:
	go build -o bin/gh-review .
	vhs docs/demo.tape
