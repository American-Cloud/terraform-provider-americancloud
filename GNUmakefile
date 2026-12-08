default: build

build:
	go build ./...

install:
	go install .

# Unit + SDK-coverage tests (no credentials, no infrastructure).
test:
	go test ./... -timeout 120s

# Acceptance tests create real, billable infrastructure on the target API.
# Export AMERICANCLOUD_API_CLIENT_ID/_SECRET and AMERICANCLOUD_API_URL.
# The provider defaults to the production API, so this target stops when the
# URL is empty or points at production.
testacc:
	@case "$${AMERICANCLOUD_API_URL:-}" in \
	  "") echo "Error: set AMERICANCLOUD_API_URL to a non-production API." >&2; exit 1 ;; \
	  *americancloud.com*) echo "Error: acceptance tests do not run against the production API." >&2; exit 1 ;; \
	esac
	TF_ACC=1 go test ./... -timeout 120m

fmt:
	gofmt -w .

vet:
	go vet ./...

# Regenerate Registry docs from schemas + examples/.
docs:
	go run github.com/hashicorp/terraform-plugin-docs/cmd/tfplugindocs@latest generate --provider-name americancloud

.PHONY: default build install test testacc fmt vet docs
