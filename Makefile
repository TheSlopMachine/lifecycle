PACKAGE ?= ./...
PATHS ?= .

.PHONY: go-vet go-test go-test-race go-fmt go-fmt-check go-tidy

go-vet:
	go vet $(PACKAGE)
	GOOS=linux go vet $(PACKAGE)
	GOOS=darwin go vet $(PACKAGE)
	GOOS=freebsd go vet $(PACKAGE)
	GOOS=windows go vet $(PACKAGE)

go-test:
	go test -count=1 $(PACKAGE)

go-test-race:
	go test -count=1 -race $(PACKAGE)

go-fmt:
	gofmt -w $(PATHS)

go-fmt-check:
	@unformatted="$$(gofmt -l $(PATHS))"; \
	if [ -n "$$unformatted" ]; then echo "Files need gofmt:"; echo "$$unformatted"; exit 1; fi

go-tidy:
	go mod tidy
