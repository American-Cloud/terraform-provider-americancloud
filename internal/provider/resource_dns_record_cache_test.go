package provider

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"

	acclient "github.com/American-Cloud/americancloud-sdk-go/client"
	"github.com/American-Cloud/americancloud-sdk-go/option"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

// dnsStub is a small API for one zone. It counts the requests of each method.
type dnsStub struct {
	mu      sync.Mutex
	records []map[string]any
	lists   int
	creates int
	deletes int
}

func (s *dnsStub) setRecords(records ...map[string]any) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.records = records
}

func (s *dnsStub) counts() (lists, creates, deletes int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.lists, s.creates, s.deletes
}

func (s *dnsStub) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	w.Header().Set("Content-Type", "application/json")
	switch r.Method {
	case http.MethodGet:
		s.lists++
		_ = json.NewEncoder(w).Encode(map[string]any{"total": len(s.records), "data": s.records})
	case http.MethodPost:
		s.creates++
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		if body["ttl"] == nil {
			body["ttl"] = 14400
		}
		s.records = append(s.records, body)
		w.WriteHeader(http.StatusCreated)
		_ = json.NewEncoder(w).Encode(body)
	case http.MethodDelete:
		s.deletes++
		w.WriteHeader(http.StatusNoContent)
	default:
		w.WriteHeader(http.StatusMethodNotAllowed)
	}
}

// newDNSRecordTest gives a record resource that talks to the stub, and a
// function that makes a state value for a model. The list cache is one for
// the process, so each test uses its own zone id, and the list of that zone is
// dropped before and after the test.
func newDNSRecordTest(t *testing.T, zone string) (*dnsRecordResource, *dnsStub, func(dnsRecordModel) tfsdk.State) {
	t.Helper()
	dnsRecordLists.invalidate(zone)
	t.Cleanup(func() { dnsRecordLists.invalidate(zone) })
	stub := &dnsStub{}
	server := httptest.NewServer(stub)
	t.Cleanup(server.Close)

	r := &dnsRecordResource{}
	r.client = acclient.NewClient(option.WithBaseURL(server.URL), option.WithToken("test"), option.WithMaxAttempts(1))

	var schemaResp resource.SchemaResponse
	r.Schema(context.Background(), resource.SchemaRequest{}, &schemaResp)
	state := func(model dnsRecordModel) tfsdk.State {
		t.Helper()
		st := tfsdk.State{Schema: schemaResp.Schema}
		if diags := st.Set(context.Background(), &model); diags.HasError() {
			t.Fatalf("state: %v", diags)
		}
		return st
	}
	return r, stub, state
}

func dnsModel(zoneID, name, recordType, content string) dnsRecordModel {
	return dnsRecordModel{
		ID:       types.StringValue(dnsRecordID(zoneID, name, recordType, content)),
		ZoneID:   types.StringValue(zoneID),
		Name:     types.StringValue(name),
		Type:     types.StringValue(recordType),
		Content:  types.StringValue(content),
		TTL:      types.Int64Value(3600),
		Priority: types.Int64Null(),
		Weight:   types.Int64Null(),
		Port:     types.Int64Null(),
	}
}

func apiRecord(name, recordType, content string) map[string]any {
	return map[string]any{"name": name, "type": recordType, "content": content, "ttl": 3600}
}

func readDNSRecord(t *testing.T, r *dnsRecordResource, st tfsdk.State) resource.ReadResponse {
	t.Helper()
	resp := resource.ReadResponse{State: st}
	r.Read(context.Background(), resource.ReadRequest{State: st}, &resp)
	if resp.Diagnostics.HasError() {
		t.Fatalf("read: %v", resp.Diagnostics)
	}
	return resp
}

// Terraform reads the records of one zone at the same time. They must share
// one list request.
func TestDNSRecordReadsShareOneList(t *testing.T) {
	const zone = "zone-shared-list"
	r, stub, state := newDNSRecordTest(t, zone)
	contents := []string{"192.0.2.1", "192.0.2.2", "192.0.2.3", "192.0.2.4", "192.0.2.5", "192.0.2.6", "192.0.2.7", "192.0.2.8", "192.0.2.9", "192.0.2.10"}
	var records []map[string]any
	for _, content := range contents {
		records = append(records, apiRecord("www", "A", content))
	}
	stub.setRecords(records...)

	var wg sync.WaitGroup
	for _, content := range contents {
		st := state(dnsModel(zone, "www", "A", content))
		wg.Add(1)
		go func() {
			defer wg.Done()
			resp := resource.ReadResponse{State: st}
			r.Read(context.Background(), resource.ReadRequest{State: st}, &resp)
			if resp.Diagnostics.HasError() || resp.State.Raw.IsNull() {
				t.Errorf("read of %s: diagnostics %v, removed %v", content, resp.Diagnostics, resp.State.Raw.IsNull())
			}
		}()
	}
	wg.Wait()
	if lists, _, _ := stub.counts(); lists != 1 {
		t.Fatalf("list requests = %d, want 1 for ten records", lists)
	}
}

// The API deletes the CNAME of a name whatever its target. With
// `create_before_destroy`, the name holds the new record when the delete of
// the old object runs. The check before the delete must read the present
// state, not a list from before the change.
func TestDNSRecordCNAMEDeleteDoesNotUseAnEarlierList(t *testing.T) {
	const zone = "zone-cname-guard"
	r, stub, state := newDNSRecordTest(t, zone)
	old := state(dnsModel(zone, "mail", "CNAME", "old.example.net"))

	stub.setRecords(apiRecord("mail", "CNAME", "old.example.net"))
	readDNSRecord(t, r, old) // the cache now holds the old target

	// The create of the new object replaced the CNAME.
	stub.setRecords(apiRecord("mail", "CNAME", "new.example.net"))

	var resp resource.DeleteResponse
	r.Delete(context.Background(), resource.DeleteRequest{State: old}, &resp)
	if resp.Diagnostics.HasError() {
		t.Fatalf("delete: %v", resp.Diagnostics)
	}
	lists, _, deletes := stub.counts()
	if deletes != 0 {
		t.Fatalf("delete requests = %d, want 0: the delete removes the new CNAME", deletes)
	}
	if lists != 2 {
		t.Fatalf("list requests = %d, want 2: the check must read the present state", lists)
	}

	// When the record of the state is still there, the delete runs.
	stub.setRecords(apiRecord("mail", "CNAME", "old.example.net"))
	r.Delete(context.Background(), resource.DeleteRequest{State: old}, &resp)
	if _, _, deletes := stub.counts(); deletes != 1 {
		t.Fatalf("delete requests = %d, want 1", deletes)
	}
}

// A create and a delete change the zone. The read after each of them must
// make a new list request.
func TestDNSRecordWriteDropsTheList(t *testing.T) {
	const zone = "zone-write-drops-list"
	r, stub, state := newDNSRecordTest(t, zone)
	stub.setRecords(apiRecord("www", "A", "192.0.2.1"))
	first := state(dnsModel(zone, "www", "A", "192.0.2.1"))
	readDNSRecord(t, r, first)
	readDNSRecord(t, r, first)
	if lists, _, _ := stub.counts(); lists != 1 {
		t.Fatalf("list requests = %d, want 1 for two reads", lists)
	}

	// Create a second record. The read after it must see the new record.
	plan := dnsModel(zone, "www", "A", "192.0.2.2")
	plan.ID = types.StringUnknown()
	planState := state(plan)
	createResp := resource.CreateResponse{State: tfsdk.State{Schema: planState.Schema}}
	r.Create(context.Background(), resource.CreateRequest{Plan: tfsdk.Plan(planState)}, &createResp)
	if createResp.Diagnostics.HasError() {
		t.Fatalf("create: %v", createResp.Diagnostics)
	}
	second := state(dnsModel(zone, "www", "A", "192.0.2.2"))
	if resp := readDNSRecord(t, r, second); resp.State.Raw.IsNull() {
		t.Fatal("the read after the create does not find the new record")
	}
	if lists, creates, _ := stub.counts(); lists != 2 || creates != 1 {
		t.Fatalf("after the create: list requests = %d, create requests = %d, want 2 and 1", lists, creates)
	}

	// Delete the first record. The read after it must not use the list from before.
	var deleteResp resource.DeleteResponse
	r.Delete(context.Background(), resource.DeleteRequest{State: first}, &deleteResp)
	if deleteResp.Diagnostics.HasError() {
		t.Fatalf("delete: %v", deleteResp.Diagnostics)
	}
	stub.setRecords(apiRecord("www", "A", "192.0.2.2"))
	if resp := readDNSRecord(t, r, first); !resp.State.Raw.IsNull() {
		t.Fatal("the read after the delete still finds the deleted record")
	}
	if lists, _, deletes := stub.counts(); lists != 3 || deletes != 1 {
		t.Fatalf("after the delete: list requests = %d, delete requests = %d, want 3 and 1", lists, deletes)
	}
}
