package provider

import (
	"encoding/json"
	"errors"
	"fmt"
	"testing"

	acsdk "github.com/American-Cloud/americancloud-sdk-go"
	"github.com/American-Cloud/americancloud-sdk-go/core"
)

// conflictFromJSON builds the error that the SDK returns for a 409 with this body.
func conflictFromJSON(t *testing.T, body string) error {
	t.Helper()
	ce := &acsdk.ConflictError{APIError: core.NewAPIError(409, nil, errors.New(body))}
	if err := json.Unmarshal([]byte(body), ce); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	return fmt.Errorf("wrapped: %w", ce)
}

func TestConflictCodeAndMessage(t *testing.T) {
	err := conflictFromJSON(t, `{"statusCode":409,"code":"vm_resize_not_supported","message":"This virtual machine is on an older plan and cannot be resized."}`)
	if got := conflictCode(err); got != "vm_resize_not_supported" {
		t.Errorf("conflictCode = %q", got)
	}
	if got := conflictMessage(err); got != "This virtual machine is on an older plan and cannot be resized." {
		t.Errorf("conflictMessage = %q", got)
	}

	list := conflictFromJSON(t, `{"statusCode":409,"code":"x","message":["first.","second."]}`)
	if got := conflictMessage(list); got != "first. second." {
		t.Errorf("conflictMessage of a list = %q", got)
	}

	other := core.NewAPIError(500, nil, errors.New("boom"))
	if conflictCode(other) != "" || conflictMessage(other) != "" {
		t.Errorf("a non-409 error must give no code and no message")
	}
}
