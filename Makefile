BIN := kubectl-wild

.PHONY: build test e2e clean

build:
	go build -o ./$(BIN) ./cmd/kubectl-wild

test:
	go test ./...

# Needs a cluster: creates and deletes the namespaces wild-e2e-a and wild-e2e-b
e2e:
	go test -tags e2e -run E2E -v ./internal/wild

clean:
	rm -f ./$(BIN)
