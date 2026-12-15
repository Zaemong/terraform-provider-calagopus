default: build

build:
	go build -o terraform-provider-calagopus .

test:
	go test ./...

# Runs the acceptance tests against the panel in CALAGOPUS_URL. Use the throwaway
# panel from testenv/up.sh, never a panel in use.
testacc:
	TF_ACC=1 go test ./... -v -count=1 -run '^TestAcc' -timeout 30m

lint:
	go vet ./...

# Formats the examples and generates docs/ from the schema, templates/ and examples/.
generate:
	cd tools; go generate ./...

.PHONY: default build test testacc lint generate
