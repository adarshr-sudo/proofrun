BIN := bin/proofrun
ADDR ?= http://127.0.0.1:7766

.PHONY: build test vet fmt demo up clean

build:
	go build -trimpath -o $(BIN) ./cmd/proofrun

test:
	go test ./...

vet:
	go vet ./...

fmt:
	gofmt -l -w .

up:
	go run ./cmd/proofrun up --listen :7766

# demo: starts the control plane on a scratch port, runs three sessions,
# prints the results, then stops the server.
demo: build
	@rm -rf .demo && mkdir -p .demo
	@./$(BIN) up --listen 127.0.0.1:7799 --data .demo > .demo/server.log 2>&1 & echo $$! > .demo/pid
	@for i in $$(seq 1 40); do curl -sf http://127.0.0.1:7799/healthz >/dev/null && break; sleep 0.1; done
	@echo "--- a task that succeeds"
	@./$(BIN) --addr http://127.0.0.1:7799 --data .demo run --repo . --task 'echo hello from proofrun'
	@echo "--- a task that fails"
	@./$(BIN) --addr http://127.0.0.1:7799 --data .demo run --repo . --task 'echo boom && exit 4' || true
	@echo "--- a task with a 1s TTL"
	@./$(BIN) --addr http://127.0.0.1:7799 --data .demo run --repo . --task 'sleep 30' --ttl 1 || true
	@echo "--- sessions"
	@./$(BIN) --addr http://127.0.0.1:7799 --data .demo sessions
	@kill $$(cat .demo/pid) 2>/dev/null || true

clean:
	rm -rf bin .demo
