.PHONY: build test fuzz cover lint vuln fmt tidy check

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
