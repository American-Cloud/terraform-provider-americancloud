package provider

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	acclient "github.com/American-Cloud/americancloud-sdk-go/client"
	"github.com/American-Cloud/americancloud-sdk-go/option"
	"github.com/hashicorp/terraform-plugin-framework-timeouts/resource/timeouts"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

// sharedListCase describes one resource that reads from the list of its
// parent. Item i of the API and model i of the state are the same object.
type sharedListCase struct {
	name  string
	new   func() resource.Resource
	model func(i int) any
	item  func(i int) map[string]any
	// change gives a plan that makes Update send a request. It is nil when
	// Update sends no request.
	change func(model any) any
	// otherParent gives the same object in a different parent. It is nil for
	// a list of the account.
	otherParent func(model any) any
}

const testTime = "2026-01-01T00:00:00Z"

func sharedListCases() []sharedListCase {
	return []sharedListCase{
		{
			name: "dns_record",
			new:  NewDNSRecordResource,
			model: func(i int) any {
				return dnsModel("zone-1", "www", "A", fmt.Sprintf("192.0.2.%d", i+1))
			},
			item: func(i int) map[string]any {
				return apiRecord("www", "A", fmt.Sprintf("192.0.2.%d", i+1))
			},
			otherParent: func(model any) any {
				m := model.(dnsRecordModel)
				return dnsModel("zone-2", m.Name.ValueString(), m.Type.ValueString(), m.Content.ValueString())
			},
		},
		{
			name: "dns_zone",
			new:  NewDNSZoneResource,
			model: func(i int) any {
				return dnsZoneModel{
					ID:        types.StringValue(fmt.Sprintf("zone-%d", i)),
					Name:      types.StringValue(fmt.Sprintf("example%d.com", i)),
					CreatedAt: types.StringValue(testTime),
				}
			},
			item: func(i int) map[string]any {
				return map[string]any{"id": fmt.Sprintf("zone-%d", i), "name": fmt.Sprintf("example%d.com", i), "createdAt": testTime}
			},
		},
		{
			name: "firewall_rule",
			new:  NewFirewallRuleResource,
			model: func(i int) any {
				return firewallRuleModel{
					ID:             types.StringValue(fmt.Sprintf("rule-%d", i)),
					IpID:           types.StringValue("ip-1"),
					Protocol:       types.StringValue("TCP"),
					StartPort:      types.Int64Value(int64(8000 + i)),
					EndPort:        types.Int64Value(int64(8000 + i)),
					SourceCidrList: types.StringValue("0.0.0.0/0"),
					Type:           types.StringValue(firewallRuleType),
					IPAddress:      types.StringValue("203.0.113.1"),
					State:          types.StringValue("Active"),
				}
			},
			item: func(i int) map[string]any {
				return map[string]any{
					"id": fmt.Sprintf("rule-%d", i), "protocol": "tcp", "startPort": 8000 + i, "endPort": 8000 + i,
					"ipAddressId": "ip-1", "ipAddress": "203.0.113.1", "state": "Active", "sourceCidrList": "0.0.0.0/0",
				}
			},
			otherParent: func(model any) any {
				m := model.(firewallRuleModel)
				m.IpID = types.StringValue("ip-2")
				return m
			},
		},
		{
			name: "port_forwarding_rule",
			new:  NewPortForwardingRuleResource,
			model: func(i int) any {
				return portForwardingRuleModel{
					ID:           types.StringValue(fmt.Sprintf("rule-%d", i)),
					IpID:         types.StringValue("ip-1"),
					VmID:         types.StringValue("vm-1"),
					PrivatePort:  types.Int64Value(int64(8000 + i)),
					PublicPort:   types.Int64Value(int64(9000 + i)),
					Protocol:     types.StringValue("TCP"),
					OpenFirewall: types.BoolNull(),
					TierID:       types.StringNull(),
					VMName:       types.StringValue("web"),
					IPAddress:    types.StringValue("203.0.113.1"),
					State:        types.StringValue("Active"),
				}
			},
			item: func(i int) map[string]any {
				return map[string]any{
					"id": fmt.Sprintf("rule-%d", i), "privatePort": 8000 + i, "publicPort": 9000 + i, "protocol": "tcp",
					"vmId": "vm-1", "vmName": "web", "ipAddressId": "ip-1", "ipAddress": "203.0.113.1", "state": "Active",
				}
			},
			otherParent: func(model any) any {
				m := model.(portForwardingRuleModel)
				m.IpID = types.StringValue("ip-2")
				return m
			},
		},
		{
			name: "load_balancer_rule",
			new:  NewLoadBalancerRuleResource,
			model: func(i int) any {
				return loadBalancerRuleModel{
					ID:             types.StringValue(fmt.Sprintf("rule-%d", i)),
					IpID:           types.StringValue("ip-1"),
					Name:           types.StringValue(fmt.Sprintf("lb-%d", i)),
					Algorithm:      types.StringValue("roundrobin"),
					PublicPort:     types.Int64Value(int64(9000 + i)),
					PrivatePort:    types.Int64Value(int64(8000 + i)),
					Protocol:       types.StringValue("tcp"),
					SourceCidrList: types.StringNull(),
					Description:    types.StringNull(),
					InstanceIDs:    types.SetNull(types.StringType),
					IPAddress:      types.StringValue("203.0.113.1"),
					NetworkID:      types.StringValue("net-1"),
					State:          types.StringValue("Active"),
				}
			},
			item: func(i int) map[string]any {
				return map[string]any{
					"id": fmt.Sprintf("rule-%d", i), "name": fmt.Sprintf("lb-%d", i), "publicPort": 9000 + i, "privatePort": 8000 + i,
					"algorithm": "roundrobin", "protocol": "tcp", "state": "Active",
					"ipAddressId": "ip-1", "ipAddress": "203.0.113.1", "networkId": "net-1",
				}
			},
			change: func(model any) any {
				m := model.(loadBalancerRuleModel)
				m.Name = types.StringValue("new-name")
				return m
			},
			otherParent: func(model any) any {
				m := model.(loadBalancerRuleModel)
				m.IpID = types.StringValue("ip-2")
				return m
			},
		},
		{
			name: "ssh_key",
			new:  NewSSHKeyResource,
			model: func(i int) any {
				return sshKeyModel{
					ID:          types.StringValue(fmt.Sprintf("key-%d", i)),
					Name:        types.StringValue(fmt.Sprintf("key-%d", i)),
					PublicKey:   types.StringValue("ssh-ed25519 AAAA example"),
					Fingerprint: types.StringValue("aa:bb"),
					PrivateKey:  types.StringNull(),
				}
			},
			item: func(i int) map[string]any {
				return map[string]any{"name": fmt.Sprintf("key-%d", i), "fingerprint": "aa:bb"}
			},
		},
		{
			name: "object_storage_unit",
			new:  NewObjectStorageUnitResource,
			model: func(i int) any {
				return objectStorageUnitModel{
					ID:         types.StringValue(fmt.Sprintf("account$unit-%d", i)),
					Name:       types.StringValue(fmt.Sprintf("unit-%d", i)),
					MaxSizeGb:  types.Int64Null(),
					MaxBuckets: types.Int64Null(),
					UsageAlert: types.Int64Null(),
					AccessKey:  types.StringValue("access"),
					SecretKey:  types.StringValue("secret"),
					CreatedAt:  types.StringValue(testTime),
				}
			},
			item: func(i int) map[string]any {
				return map[string]any{"storageUnitId": fmt.Sprintf("account$unit-%d", i), "createdAt": testTime}
			},
			change: func(model any) any {
				m := model.(objectStorageUnitModel)
				m.MaxSizeGb = types.Int64Value(5)
				return m
			},
		},
		{
			name: "object_storage_access_key",
			new:  NewObjectStorageAccessKeyResource,
			model: func(i int) any {
				return objectStorageAccessKeyModel{
					ID:            types.StringValue(fmt.Sprintf("unit-1/AK%d", i)),
					StorageUnitID: types.StringValue("unit-1"),
					Label:         types.StringValue(fmt.Sprintf("label-%d", i)),
					AccessKey:     types.StringValue(fmt.Sprintf("AK%d", i)),
					SecretKey:     types.StringValue("secret"),
					CreatedAt:     types.StringValue(testTime),
					Timeouts: timeouts.Value{Object: types.ObjectNull(map[string]attr.Type{
						"create": types.StringType,
						"delete": types.StringType,
					})},
				}
			},
			item: func(i int) map[string]any {
				return map[string]any{"accessKey": fmt.Sprintf("AK%d", i), "secretKey": "secret", "label": fmt.Sprintf("label-%d", i), "createdAt": testTime}
			},
			otherParent: func(model any) any {
				m := model.(objectStorageAccessKeyModel)
				m.StorageUnitID = types.StringValue("unit-2")
				m.ID = types.StringValue("unit-2/" + m.AccessKey.ValueString())
				return m
			},
		},
	}
}

// listStub is a small API for one resource type. A GET answers with the list
// and adds to the count. A write answers with the first item, which has the
// shape of the create and update answers.
type listStub struct {
	mu         sync.Mutex
	items      []map[string]any
	lists      int
	failWrites bool // a write answers 500
}

func (s *listStub) setFailWrites(fail bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.failWrites = fail
}

func (s *listStub) listRequests() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.lists
}

func (s *listStub) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	w.Header().Set("Content-Type", "application/json")
	switch {
	case r.Method != http.MethodGet && s.failWrites:
		w.WriteHeader(http.StatusInternalServerError)
		_ = json.NewEncoder(w).Encode(map[string]any{"statusCode": 500, "message": "Internal server error"})
	case r.Method != http.MethodGet:
		_ = json.NewEncoder(w).Encode(s.items[0])
	case strings.HasSuffix(r.URL.Path, "/instances"), strings.HasSuffix(r.URL.Path, "/keys"):
		// Not the list of the parent: the VMs of one load balancer rule, and
		// the original keys of one storage unit.
		_ = json.NewEncoder(w).Encode(map[string]any{"total": 0, "data": []any{}, "accessKey": "access", "secretKey": "secret"})
	default:
		s.lists++
		_ = json.NewEncoder(w).Encode(map[string]any{"total": len(s.items), "data": s.items})
	}
}

// sharedListTest holds one resource that talks to a stub. Each test has its
// own client, and the client is a part of the cache key, so the tests do not
// share a list.
type sharedListTest struct {
	t        *testing.T
	resource resource.Resource
	stub     *listStub
	schema   resource.SchemaResponse
}

func newSharedListTest(t *testing.T, c sharedListCase, items int) *sharedListTest {
	t.Helper()
	stub := &listStub{}
	for i := range items {
		stub.items = append(stub.items, c.item(i))
	}
	server := httptest.NewServer(stub)
	t.Cleanup(server.Close)

	r := c.new()
	client := acclient.NewClient(option.WithBaseURL(server.URL), option.WithToken("test"), option.WithMaxAttempts(1))
	var configured resource.ConfigureResponse
	r.(resource.ResourceWithConfigure).Configure(context.Background(), resource.ConfigureRequest{ProviderData: client}, &configured)
	if configured.Diagnostics.HasError() {
		t.Fatalf("configure: %v", configured.Diagnostics)
	}
	test := &sharedListTest{t: t, resource: r, stub: stub}
	r.Schema(context.Background(), resource.SchemaRequest{}, &test.schema)
	return test
}

func (s *sharedListTest) state(model any) tfsdk.State {
	s.t.Helper()
	st := tfsdk.State{Schema: s.schema.Schema}
	if diags := st.Set(context.Background(), model); diags.HasError() {
		s.t.Fatalf("state: %v", diags)
	}
	return st
}

// read reads the object and reports if the Read found it.
func (s *sharedListTest) read(model any) (found bool, err error) {
	st := s.state(model)
	resp := resource.ReadResponse{State: st}
	s.resource.Read(context.Background(), resource.ReadRequest{State: st}, &resp)
	if resp.Diagnostics.HasError() {
		return false, fmt.Errorf("%v", resp.Diagnostics)
	}
	return !resp.State.Raw.IsNull(), nil
}

// mustReadNewList reads the object and fails the test unless the Read made
// one new list request.
func (s *sharedListTest) mustReadNewList(after string, model any) {
	s.t.Helper()
	before := s.stub.listRequests()
	if found, err := s.read(model); err != nil || !found {
		s.t.Fatalf("read after %s: found %v, error %v", after, found, err)
	}
	if got := s.stub.listRequests() - before; got != 1 {
		s.t.Fatalf("read after %s: %d new list requests, want 1: the write must drop the list", after, got)
	}
}

// Terraform reads the resources of one parent at the same time. They must
// share one list request.
func TestSharedListReadsShareOneRequest(t *testing.T) {
	const readers = 10
	for _, c := range sharedListCases() {
		t.Run(c.name, func(t *testing.T) {
			test := newSharedListTest(t, c, readers)
			var wg sync.WaitGroup
			for i := range readers {
				wg.Add(1)
				go func() {
					defer wg.Done()
					if found, err := test.read(c.model(i)); err != nil || !found {
						t.Errorf("read of item %d: found %v, error %v", i, found, err)
					}
				}()
			}
			wg.Wait()
			if lists := test.stub.listRequests(); lists != 1 {
				t.Fatalf("list requests = %d, want 1 for %d resources", lists, readers)
			}
		})
	}
}

// A create, an update and a delete change the list. The read after each of
// them must make a new list request.
func TestSharedListWriteDropsTheList(t *testing.T) {
	ctx := context.Background()
	for _, c := range sharedListCases() {
		t.Run(c.name, func(t *testing.T) {
			test := newSharedListTest(t, c, 2)
			for i := range 2 {
				if found, err := test.read(c.model(i)); err != nil || !found {
					t.Fatalf("read of item %d: found %v, error %v", i, found, err)
				}
			}
			if lists := test.stub.listRequests(); lists != 1 {
				t.Fatalf("list requests = %d, want 1 for two reads", lists)
			}

			created := resource.CreateResponse{State: tfsdk.State{Schema: test.schema.Schema}}
			test.resource.Create(ctx, resource.CreateRequest{Plan: tfsdk.Plan(test.state(c.model(1)))}, &created)
			if created.Diagnostics.HasError() {
				t.Fatalf("create: %v", created.Diagnostics)
			}
			test.mustReadNewList("the create", c.model(0))

			if c.change != nil {
				updated := resource.UpdateResponse{State: tfsdk.State{Schema: test.schema.Schema}}
				test.resource.Update(ctx, resource.UpdateRequest{
					Plan:  tfsdk.Plan(test.state(c.change(c.model(0)))),
					State: test.state(c.model(0)),
				}, &updated)
				if updated.Diagnostics.HasError() {
					t.Fatalf("update: %v", updated.Diagnostics)
				}
				test.mustReadNewList("the update", c.model(0))
			}

			var deleted resource.DeleteResponse
			test.resource.Delete(ctx, resource.DeleteRequest{State: test.state(c.model(1))}, &deleted)
			if deleted.Diagnostics.HasError() {
				t.Fatalf("delete: %v", deleted.Diagnostics)
			}
			test.mustReadNewList("the delete", c.model(0))
		})
	}
}

// Two provider configurations in one process must not share a list: the
// accounts can be different.
func TestSharedListIsSeparateForEachClient(t *testing.T) {
	c := sharedListCases()[0]
	first := newSharedListTest(t, c, 1)
	second := newSharedListTest(t, c, 1)
	for _, test := range []*sharedListTest{first, second} {
		if found, err := test.read(c.model(0)); err != nil || !found {
			t.Fatalf("read: found %v, error %v", found, err)
		}
	}
	if a, b := first.stub.listRequests(), second.stub.listRequests(); a != 1 || b != 1 {
		t.Fatalf("list requests = %d and %d, want 1 for each client", a, b)
	}
}

// The parent is a part of the cache key. The resources of two parents must
// not share a list: a rule of one public IP is not in the list of a different
// IP, so its Read would remove it from state.
func TestSharedListIsSeparateForEachParent(t *testing.T) {
	for _, c := range sharedListCases() {
		if c.otherParent == nil {
			continue
		}
		t.Run(c.name, func(t *testing.T) {
			test := newSharedListTest(t, c, 1)
			for _, model := range []any{c.model(0), c.otherParent(c.model(0))} {
				if found, err := test.read(model); err != nil || !found {
					t.Fatalf("read: found %v, error %v", found, err)
				}
			}
			if lists := test.stub.listRequests(); lists != 2 {
				t.Fatalf("list requests = %d, want 2: one for each parent", lists)
			}
		})
	}
}

// A write that fails can still change the list, for example when the answer
// is lost. The read after it must make a new list request.
func TestSharedListFailedWriteDropsTheList(t *testing.T) {
	ctx := context.Background()
	for _, c := range sharedListCases() {
		t.Run(c.name, func(t *testing.T) {
			test := newSharedListTest(t, c, 2)
			if found, err := test.read(c.model(0)); err != nil || !found {
				t.Fatalf("read: found %v, error %v", found, err)
			}
			test.stub.setFailWrites(true)

			created := resource.CreateResponse{State: tfsdk.State{Schema: test.schema.Schema}}
			test.resource.Create(ctx, resource.CreateRequest{Plan: tfsdk.Plan(test.state(c.model(1)))}, &created)
			if !created.Diagnostics.HasError() {
				t.Fatal("create: no error from a failed request")
			}
			test.mustReadNewList("the failed create", c.model(0))

			if c.change != nil {
				updated := resource.UpdateResponse{State: tfsdk.State{Schema: test.schema.Schema}}
				test.resource.Update(ctx, resource.UpdateRequest{
					Plan:  tfsdk.Plan(test.state(c.change(c.model(0)))),
					State: test.state(c.model(0)),
				}, &updated)
				if !updated.Diagnostics.HasError() {
					t.Fatal("update: no error from a failed request")
				}
				test.mustReadNewList("the failed update", c.model(0))
			}

			var deleted resource.DeleteResponse
			test.resource.Delete(ctx, resource.DeleteRequest{State: test.state(c.model(1))}, &deleted)
			if !deleted.Diagnostics.HasError() {
				t.Fatal("delete: no error from a failed request")
			}
			test.mustReadNewList("the failed delete", c.model(0))
		})
	}
}
