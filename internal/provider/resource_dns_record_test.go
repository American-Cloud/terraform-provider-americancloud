package provider

import (
	"strings"
	"testing"

	acsdk "github.com/American-Cloud/americancloud-sdk-go"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

func intPtr(i int) *int { return &i }

// The API stores a different spelling from the one that a create sends. The
// Read must find the record in the two spellings.
func TestSameRecordName(t *testing.T) {
	cases := []struct {
		a, b string
		want bool
	}{
		{"www", "www", true},
		{"www", "WWW", true},
		{"@", "@", true},
		{"www", "www2", false},
		{"www", "www.", false},
	}
	for _, c := range cases {
		if got := sameRecordName(c.a, c.b); got != c.want {
			t.Errorf("sameRecordName(%q, %q) = %v, want %v", c.a, c.b, got, c.want)
		}
	}
}

func TestSameRecordContent(t *testing.T) {
	cases := []struct {
		recordType, stored, sent string
		want                     bool
	}{
		{"A", "192.0.2.10", "192.0.2.10", true},
		{"A", "192.0.2.10", "192.0.2.11", false},
		{"AAAA", "2001:db8::1", "2001:0DB8:0000:0000:0000:0000:0000:0001", true},
		{"AAAA", "2001:db8::1", "2001:DB8::1", true},
		{"AAAA", "2001:db8::1", "2001:db8::2", false},
		{"CNAME", "Target.Example.NET", "Target.Example.NET.", true},
		{"CNAME", "target.example.net", "Target.Example.NET", true},
		{"CNAME", "target.example.net", "other.example.net", false},
		{"MX", "Mail.Example.COM", "Mail.Example.COM.", true},
		{"NS", "NS1.Example.ORG", "ns1.example.org.", true},
		{"SRV", "Sip.Example.COM", "Sip.Example.COM.", true},
		{"TXT", "Hello World", `"Hello World"`, true},
		{"TXT", "v=spf1 include:Example.COM ~all", "v=spf1 include:Example.COM ~all", true},
		// A TXT value keeps its case and its final dot.
		{"TXT", "Hello World", "hello world", false},
		{"TXT", "value", "value.", false},
		// A value that is not an IP address has one spelling only.
		{"A", "not-an-ip", "NOT-AN-IP", false},
	}
	for _, c := range cases {
		if got := sameRecordContent(c.recordType, c.stored, c.sent); got != c.want {
			t.Errorf("sameRecordContent(%q, %q, %q) = %v, want %v", c.recordType, c.stored, c.sent, got, c.want)
		}
	}
}

// Two SRV values of one name can have the same target. The priority, the
// weight and the port tell them apart.
func TestRecordMatchesState(t *testing.T) {
	state := dnsRecordModel{
		Name:     types.StringValue("_sip._tcp"),
		Type:     types.StringValue("SRV"),
		Content:  types.StringValue("sip.example.com."),
		Priority: types.Int64Value(10),
		Weight:   types.Int64Value(5),
		Port:     types.Int64Value(5061),
	}
	rec := func(port int) *acsdk.RecordResponseDto {
		return &acsdk.RecordResponseDto{
			Name: "_sip._tcp", Type: "SRV", Content: "sip.example.com",
			Priority: intPtr(10), Weight: intPtr(5), Port: intPtr(port),
		}
	}
	if recordMatchesState(rec(5060), state) {
		t.Error("the value with port 5060 matches a state with port 5061")
	}
	if !recordMatchesState(rec(5061), state) {
		t.Error("the value with port 5061 does not match its state")
	}

	// A different type with the same name and value is a different record.
	other := rec(5061)
	other.Type = "CNAME"
	if recordMatchesState(other, state) {
		t.Error("a CNAME matches an SRV state")
	}

	// After an import the state has no priority, weight or port.
	imported := dnsRecordModel{
		Name:     types.StringValue("_sip._tcp"),
		Type:     types.StringValue("SRV"),
		Content:  types.StringValue("sip.example.com"),
		Priority: types.Int64Null(),
		Weight:   types.Int64Null(),
		Port:     types.Int64Null(),
	}
	if !recordMatchesState(rec(5060), imported) {
		t.Error("an imported state with no selector does not match the value")
	}
}

func TestDeleteRecordBody(t *testing.T) {
	model := func(recordType string) dnsRecordModel {
		return dnsRecordModel{
			ZoneID:   types.StringValue("zone-1"),
			Name:     types.StringValue("name"),
			Type:     types.StringValue(recordType),
			Content:  types.StringValue("value"),
			Priority: types.Int64Value(10),
			Weight:   types.Int64Value(5),
			Port:     types.Int64Value(5060),
		}
	}

	srv := deleteRecordBody(model("SRV"))
	if srv.Content == nil || *srv.Content != "value" {
		t.Fatalf("SRV: content = %v, want value", srv.Content)
	}
	if srv.Priority == nil || *srv.Priority != 10 || srv.Weight == nil || *srv.Weight != 5 || srv.Port == nil || *srv.Port != 5060 {
		t.Errorf("SRV: priority, weight, port = %v, %v, %v, want 10, 5, 5060", srv.Priority, srv.Weight, srv.Port)
	}

	mx := deleteRecordBody(model("MX"))
	if mx.Priority == nil || *mx.Priority != 10 {
		t.Errorf("MX: priority = %v, want 10", mx.Priority)
	}
	if mx.Weight != nil || mx.Port != nil {
		t.Errorf("MX: weight and port = %v, %v, want none", mx.Weight, mx.Port)
	}

	// The other types have one selector: the content.
	a := deleteRecordBody(model("A"))
	if a.Priority != nil || a.Weight != nil || a.Port != nil {
		t.Errorf("A: priority, weight, port = %v, %v, %v, want none", a.Priority, a.Weight, a.Port)
	}
}

// The API ignores a priority, a weight and a port on a type that does not hold
// them: a create accepts the value, and the list does not return it. Such a
// value in state must not hide the record.
func TestRecordMatchesStateIgnoresUnusedSelectors(t *testing.T) {
	a := dnsRecordModel{
		Name:     types.StringValue("www"),
		Type:     types.StringValue("A"),
		Content:  types.StringValue("192.0.2.10"),
		Priority: types.Int64Value(10),
		Weight:   types.Int64Value(5),
		Port:     types.Int64Value(8080),
	}
	if !recordMatchesState(&acsdk.RecordResponseDto{Name: "www", Type: "A", Content: "192.0.2.10"}, a) {
		t.Error("an A record does not match a state that has a priority, a weight and a port")
	}

	// An MX record holds a priority only.
	mx := dnsRecordModel{
		Name:     types.StringValue("@"),
		Type:     types.StringValue("MX"),
		Content:  types.StringValue("mail.example.com"),
		Priority: types.Int64Value(10),
		Weight:   types.Int64Value(5),
		Port:     types.Int64Value(25),
	}
	mxRec := func(priority int) *acsdk.RecordResponseDto {
		return &acsdk.RecordResponseDto{Name: "@", Type: "MX", Content: "mail.example.com", Priority: intPtr(priority)}
	}
	if !recordMatchesState(mxRec(10), mx) {
		t.Error("an MX record does not match a state that has a weight and a port")
	}
	if recordMatchesState(mxRec(20), mx) {
		t.Error("an MX record with priority 20 matches a state with priority 10")
	}
}

// The value 0 is a priority, not an absent priority.
func TestSelectorZero(t *testing.T) {
	state := dnsRecordModel{
		ZoneID:   types.StringValue("zone-1"),
		Name:     types.StringValue("@"),
		Type:     types.StringValue("MX"),
		Content:  types.StringValue("mail.example.com"),
		Priority: types.Int64Value(0),
	}
	rec := func(priority int) *acsdk.RecordResponseDto {
		return &acsdk.RecordResponseDto{Name: "@", Type: "MX", Content: "mail.example.com", Priority: intPtr(priority)}
	}
	if !recordMatchesState(rec(0), state) {
		t.Error("priority 0 does not match priority 0")
	}
	if recordMatchesState(rec(10), state) {
		t.Error("priority 10 matches a state with priority 0")
	}
	if body := deleteRecordBody(state); body.Priority == nil || *body.Priority != 0 {
		t.Errorf("delete body priority = %v, want 0", body.Priority)
	}
	if model := recordModelForState(state, rec(0)); model.Priority.IsNull() || model.Priority.ValueInt64() != 0 {
		t.Errorf("state priority = %v, want 0", model.Priority)
	}
}

func TestSelectRecord(t *testing.T) {
	srv := func(port int) *acsdk.RecordResponseDto {
		return &acsdk.RecordResponseDto{
			Name: "_sip._tcp", Type: "SRV", Content: "sip.example.com",
			Priority: intPtr(10), Weight: intPtr(5), Port: intPtr(port),
		}
	}
	records := []*acsdk.RecordResponseDto{
		{Name: "www", Type: "A", Content: "192.0.2.10"},
		srv(5060),
		srv(5061),
	}
	state := func(port types.Int64) dnsRecordModel {
		m := dnsRecordModel{
			Name:     types.StringValue("_sip._tcp"),
			Type:     types.StringValue("SRV"),
			Content:  types.StringValue("sip.example.com"),
			Priority: types.Int64Null(),
			Weight:   types.Int64Null(),
			Port:     port,
		}
		if !port.IsNull() {
			m.Priority = types.Int64Value(10)
			m.Weight = types.Int64Value(5)
		}
		return m
	}

	// A state with the numbers selects its own record.
	got, err := selectRecord(records, state(types.Int64Value(5061)))
	if err != nil || got == nil || *got.Port != 5061 {
		t.Fatalf("port 5061: got %v, %v", got, err)
	}

	// An import with no numbers matches the two records. A guess can put the
	// wrong record in state, so the result is an error.
	got, err = selectRecord(records, state(types.Int64Null()))
	if err == nil || got != nil {
		t.Fatalf("two matches: got %v, %v, want an error", got, err)
	}

	// An import with no numbers is correct when one record matches.
	got, err = selectRecord(records[:2], state(types.Int64Null()))
	if err != nil || got == nil || *got.Port != 5060 {
		t.Fatalf("one match: got %v, %v", got, err)
	}

	// Two NS targets that differ only in letter case match one state. The
	// record with the exact spelling wins.
	ns := []*acsdk.RecordResponseDto{
		{Name: "@", Type: "NS", Content: "NS1.example.org"},
		{Name: "@", Type: "NS", Content: "ns1.example.org"},
	}
	nsState := dnsRecordModel{Name: types.StringValue("@"), Type: types.StringValue("NS"), Content: types.StringValue("ns1.example.org")}
	got, err = selectRecord(ns, nsState)
	if err != nil || got != ns[1] {
		t.Fatalf("exact spelling: got %v, %v, want the second record", got, err)
	}
	// With no exact spelling the result is an error, with no import advice
	// about a priority: an NS record has none.
	nsState.Content = types.StringValue("Ns1.Example.Org.")
	got, err = selectRecord(ns, nsState)
	if err == nil || got != nil || strings.Contains(err.Error(), "priority") {
		t.Fatalf("two NS matches: got %v, %v, want an error with no priority advice", got, err)
	}

	// A record that is not in the zone gives nil and no error. The Read then
	// removes the resource from state. A record of the same name and target
	// with a different port is a different record.
	got, err = selectRecord(records, state(types.Int64Value(5062)))
	if err != nil || got != nil {
		t.Fatalf("no match: got %v, %v, want nil, nil", got, err)
	}
}

func TestRecordModelForState(t *testing.T) {
	// The state keeps its spelling of the name and of the content. The TTL
	// comes from the API.
	prior := dnsRecordModel{
		ID:       types.StringValue("zone-1/WWW/AAAA/2001:0DB8:0000:0000:0000:0000:0000:0001"),
		ZoneID:   types.StringValue("zone-1"),
		Name:     types.StringValue("WWW"),
		Type:     types.StringValue("AAAA"),
		Content:  types.StringValue("2001:0DB8:0000:0000:0000:0000:0000:0001"),
		TTL:      types.Int64Value(300),
		Priority: types.Int64Value(10),
		Weight:   types.Int64Null(),
		Port:     types.Int64Null(),
	}
	model := recordModelForState(prior, &acsdk.RecordResponseDto{Name: "www", Type: "AAAA", Content: "2001:db8::1", TTL: 600})
	if model.Name != prior.Name || model.Content != prior.Content || model.ID != prior.ID {
		t.Errorf("name, content, id = %v, %v, %v, want the values of the state", model.Name, model.Content, model.ID)
	}
	if model.TTL.ValueInt64() != 600 {
		t.Errorf("ttl = %v, want 600", model.TTL)
	}
	// An AAAA record holds no priority, so the API returns none. The value of
	// the state stays: a null value would make each plan replace the record.
	if model.Priority != prior.Priority {
		t.Errorf("priority = %v, want %v", model.Priority, prior.Priority)
	}

	// An MX record takes its priority from the API. An import sets none, and
	// the first Read fills it.
	imported := dnsRecordModel{
		ZoneID:   types.StringValue("zone-1"),
		Name:     types.StringValue("@"),
		Type:     types.StringValue("MX"),
		Content:  types.StringValue("mail.example.com"),
		Priority: types.Int64Null(),
		Weight:   types.Int64Null(),
		Port:     types.Int64Null(),
	}
	model = recordModelForState(imported, &acsdk.RecordResponseDto{Name: "@", Type: "MX", Content: "mail.example.com", TTL: 14400, Priority: intPtr(10)})
	if model.Priority.ValueInt64() != 10 || !model.Weight.IsNull() || !model.Port.IsNull() {
		t.Errorf("MX priority, weight, port = %v, %v, %v, want 10, null, null", model.Priority, model.Weight, model.Port)
	}
	if model.ID.ValueString() != "zone-1/@/MX/mail.example.com" {
		t.Errorf("id = %v", model.ID)
	}
}

func TestDNSRecordNamePattern(t *testing.T) {
	cases := map[string]bool{
		"www":              true,
		"@":                true,
		"_sip._tcp":        true,
		"a.b":              true,
		"www.":             false,
		"www.example.com.": false,
		".":                false,
	}
	for name, want := range cases {
		if got := dnsRecordNamePattern.MatchString(name); got != want {
			t.Errorf("name %q: valid = %v, want %v", name, got, want)
		}
	}
}

func TestParseDNSRecordImportID(t *testing.T) {
	type want struct {
		content                string
		priority, weight, port types.Int64
	}
	null := types.Int64Null()
	ok := map[string]want{
		"zone-1/www/A/192.0.2.10":                     {"192.0.2.10", null, null, null},
		"zone-1/@/TXT/a/b/c":                          {"a/b/c", null, null, null},
		"zone-1/@/MX/mail.example.com":                {"mail.example.com", null, null, null},
		"zone-1/@/MX/mail.example.com/0":              {"mail.example.com", types.Int64Value(0), null, null},
		"zone-1/_sip._tcp/SRV/sip.example.com":        {"sip.example.com", null, null, null},
		"zone-1/_sip._tcp/SRV/sip.example.com/10/5/1": {"sip.example.com", types.Int64Value(10), types.Int64Value(5), types.Int64Value(1)},
	}
	for id, w := range ok {
		model, err := parseDNSRecordImportID(id)
		if err != nil {
			t.Errorf("%q: %v", id, err)
			continue
		}
		if model.Content.ValueString() != w.content || model.Priority != w.priority || model.Weight != w.weight || model.Port != w.port {
			t.Errorf("%q: content, priority, weight, port = %v, %v, %v, %v", id, model.Content, model.Priority, model.Weight, model.Port)
		}
	}
	if model, _ := parseDNSRecordImportID("zone-1/@/MX/mail.example.com/10"); model.ID.ValueString() != "zone-1/@/MX/mail.example.com" {
		t.Errorf("id = %v, want the id with no priority", model.ID)
	}

	bad := []string{
		"zone-1/www/A",
		"zone-1/@/MX/mail.example.com/10/5",
		"zone-1/@/MX/mail.example.com/ten",
		"zone-1/@/MX/mail.example.com/-1",
		"zone-1/_sip._tcp/SRV/sip.example.com/10",
		"zone-1/_sip._tcp/SRV/sip.example.com/10/5/1/2",
	}
	for _, id := range bad {
		if _, err := parseDNSRecordImportID(id); err == nil {
			t.Errorf("%q: want an error", id)
		}
	}
}
