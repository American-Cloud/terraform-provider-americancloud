package provider

import (
	"context"
	"fmt"
	"net/netip"
	"regexp"
	"strconv"
	"strings"

	acsdk "github.com/American-Cloud/americancloud-sdk-go"
	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/int64planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-log/tflog"
)

var (
	_ resource.Resource                = (*dnsRecordResource)(nil)
	_ resource.ResourceWithConfigure   = (*dnsRecordResource)(nil)
	_ resource.ResourceWithImportState = (*dnsRecordResource)(nil)
)

var dnsRecordTypes = []string{"A", "AAAA", "CNAME", "MX", "NS", "SRV", "TXT"}

// dnsRecordNamePattern refuses a name with a final dot. The API reads such a
// name as a full domain name, and the list then gives a different name, so the
// record cannot stay in state.
var dnsRecordNamePattern = regexp.MustCompile(`^(.*[^.])?$`)

// dnsRecordLists holds the record list of each zone for a short time, keyed by
// the zone id. Each record resource reads the full list of its zone, and
// Terraform reads many records at the same time: see listCache.
var dnsRecordLists = newListCache[*acsdk.RecordResponseDto]()

// NewDNSRecordResource — sdkRef: dnsRecords.CreateDNSRecords / ListDNSRecords / DeleteDNSRecords.
// NOT_EXPOSED: dnsRecords.UpdateDNSRecords — each attribute forces a
// replacement, so the resource has no in-place update.
func NewDNSRecordResource() resource.Resource { return &dnsRecordResource{} }

type dnsRecordResource struct {
	baseResource
}

type dnsRecordModel struct {
	ID       types.String `tfsdk:"id"`
	ZoneID   types.String `tfsdk:"zone_id"`
	Name     types.String `tfsdk:"name"`
	Type     types.String `tfsdk:"type"`
	Content  types.String `tfsdk:"content"`
	TTL      types.Int64  `tfsdk:"ttl"`
	Priority types.Int64  `tfsdk:"priority"`
	Weight   types.Int64  `tfsdk:"weight"`
	Port     types.Int64  `tfsdk:"port"`
}

func (r *dnsRecordResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_dns_record"
}

func (r *dnsRecordResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	// Each attribute forces a replacement: the API has no stable record id, so a
	// change is a delete and then a create. The delete selects one value with
	// content, and with priority, weight and port for MX and SRV, so the other
	// values of the name stay.
	requiresReplaceStr := []planmodifier.String{stringplanmodifier.RequiresReplace()}
	resp.Schema = schema.Schema{
		MarkdownDescription: "A DNS record within a zone. Any change replaces the record " +
			"(the API has no stable record id). Manage one record value per resource. " +
			"All records with the same name and type share one TTL, so give them the same `ttl`.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "Synthetic identifier: `zoneId/name/type/content`.",
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"zone_id": schema.StringAttribute{
				Required:            true,
				MarkdownDescription: "DNS zone identifier (from `americancloud_dns_zone`).",
				PlanModifiers:       requiresReplaceStr,
			},
			"name": schema.StringAttribute{
				Required:            true,
				MarkdownDescription: "Hostname relative to the zone, with no final dot. Use `@` for the zone apex.",
				Validators: []validator.String{
					stringvalidator.RegexMatches(dnsRecordNamePattern,
						"must not end with a dot. Give the name relative to the zone, or `@` for the zone apex"),
				},
				PlanModifiers: requiresReplaceStr,
			},
			"type": schema.StringAttribute{
				Required:            true,
				MarkdownDescription: "Record type: one of A, AAAA, CNAME, MX, NS, SRV, TXT.",
				Validators:          []validator.String{stringvalidator.OneOf(dnsRecordTypes...)},
				PlanModifiers:       requiresReplaceStr,
			},
			"content": schema.StringAttribute{
				Required:            true,
				MarkdownDescription: "Record value: an IP for A/AAAA, a hostname for CNAME/NS/MX, or text for TXT.",
				PlanModifiers:       requiresReplaceStr,
			},
			"ttl": schema.Int64Attribute{
				Optional: true,
				Computed: true,
				MarkdownDescription: "Time to live in seconds (60–86400). Omit to use 14400. " +
					"All records with the same name and type share one TTL, so give them the same `ttl`.",
				Validators: []validator.Int64{int64validator.Between(60, 86400)},
				PlanModifiers: []planmodifier.Int64{
					int64planmodifier.RequiresReplace(),
					int64planmodifier.UseStateForUnknown(),
				},
			},
			"priority": schema.Int64Attribute{
				Optional:            true,
				MarkdownDescription: "Priority. Required for MX and SRV records.",
				PlanModifiers:       []planmodifier.Int64{int64planmodifier.RequiresReplace()},
			},
			"weight": schema.Int64Attribute{
				Optional:            true,
				MarkdownDescription: "Weight. Required for SRV records.",
				PlanModifiers:       []planmodifier.Int64{int64planmodifier.RequiresReplace()},
			},
			"port": schema.Int64Attribute{
				Optional:            true,
				MarkdownDescription: "Port. Required for SRV records.",
				PlanModifiers:       []planmodifier.Int64{int64planmodifier.RequiresReplace()},
			},
		},
	}
}

func (r *dnsRecordResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan dnsRecordModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	rec, err := r.client.DNSRecords.CreateDNSRecords(ctx, &acsdk.CreateRecordDto{
		ZoneID:   plan.ZoneID.ValueString(),
		Name:     plan.Name.ValueString(),
		Type:     acsdk.CreateRecordDtoType(plan.Type.ValueString()),
		Content:  plan.Content.ValueString(),
		TTL:      int64ToFloatPtr(plan.TTL),
		Priority: int64ToIntPtr(plan.Priority),
		Weight:   int64ToIntPtr(plan.Weight),
		Port:     int64ToIntPtr(plan.Port),
	})
	// The zone has a new record, or can have one after an error with no answer.
	dnsRecordLists.invalidate(plan.ZoneID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Error creating DNS record", err.Error())
		return
	}

	state := recordModelForState(plan, rec)
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *dnsRecordResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state dnsRecordModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	rec, err := r.findRecord(ctx, state)
	// A zone that is gone has no records.
	if isNotFound(err) {
		resp.State.RemoveResource(ctx)
		return
	}
	if err != nil {
		resp.Diagnostics.AddError("Error reading DNS records", err.Error())
		return
	}
	if rec == nil {
		resp.State.RemoveResource(ctx)
		return
	}

	model := recordModelForState(state, rec)
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}

// Update is unreachable: every attribute forces replacement.
func (r *dnsRecordResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	setPlanToState[dnsRecordModel](ctx, req, resp)
}

func (r *dnsRecordResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state dnsRecordModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	// The API does not match the content of a CNAME: the delete removes the
	// CNAME of the name, whatever its target. A create replaces a CNAME, so
	// with `create_before_destroy` the name holds the new record when this
	// delete runs. Delete only when the record of the state is still there.
	if state.Type.ValueString() == "CNAME" {
		// This read decides a delete, so it must not use an earlier list.
		dnsRecordLists.invalidate(state.ZoneID.ValueString())
		rec, err := r.findRecord(ctx, state)
		if isNotFound(err) {
			return
		}
		if err != nil {
			resp.Diagnostics.AddError("Error reading DNS records", err.Error())
			return
		}
		if rec == nil {
			return
		}
	}

	err := r.client.DNSRecords.DeleteDNSRecords(ctx, deleteRecordBody(state))
	dnsRecordLists.invalidate(state.ZoneID.ValueString())
	// A zone that is gone has no records.
	if err != nil && !isNotFound(err) {
		resp.Diagnostics.AddError("Error deleting DNS record", err.Error())
	}
}

func (r *dnsRecordResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	model, err := parseDNSRecordImportID(req.ID)
	if err != nil {
		resp.Diagnostics.AddError("Invalid import ID", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), model.ID)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("zone_id"), model.ZoneID)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("name"), model.Name)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("type"), model.Type)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("content"), model.Content)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("priority"), model.Priority)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("weight"), model.Weight)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("port"), model.Port)...)
}

// parseDNSRecordImportID reads the composite import id
// `zoneId/name/type/content`. The content of a TXT record can contain a slash.
// An MX id can end with `/priority`, and an SRV id with
// `/priority/weight/port`: several MX or SRV records of a name can have the
// same target, and these numbers select one of them.
func parseDNSRecordImportID(id string) (dnsRecordModel, error) {
	parts := strings.SplitN(id, "/", 4)
	if len(parts) != 4 {
		return dnsRecordModel{}, fmt.Errorf("expected `zoneId/name/type/content`")
	}
	model := dnsRecordModel{
		ZoneID:   types.StringValue(parts[0]),
		Name:     types.StringValue(parts[1]),
		Type:     types.StringValue(parts[2]),
		Content:  types.StringValue(parts[3]),
		Priority: types.Int64Null(),
		Weight:   types.Int64Null(),
		Port:     types.Int64Null(),
	}

	// A hostname contains no slash, so each slash in an MX or SRV content
	// starts a number.
	var numbers []*types.Int64
	expected := "`zoneId/name/type/content`"
	switch parts[2] {
	case "MX":
		numbers = []*types.Int64{&model.Priority}
		expected = "`zoneId/name/MX/content` or `zoneId/name/MX/content/priority`"
	case "SRV":
		numbers = []*types.Int64{&model.Priority, &model.Weight, &model.Port}
		expected = "`zoneId/name/SRV/content` or `zoneId/name/SRV/content/priority/weight/port`"
	}
	if fields := strings.Split(parts[3], "/"); numbers != nil && len(fields) > 1 {
		if len(fields) != len(numbers)+1 {
			return dnsRecordModel{}, fmt.Errorf("expected %s", expected)
		}
		for i, field := range fields[1:] {
			n, err := strconv.ParseInt(field, 10, 32)
			if err != nil || n < 0 {
				return dnsRecordModel{}, fmt.Errorf("%q is not a number; expected %s", field, expected)
			}
			*numbers[i] = types.Int64Value(n)
		}
		model.Content = types.StringValue(fields[0])
	}

	model.ID = types.StringValue(dnsRecordID(parts[0], parts[1], parts[2], model.Content.ValueString()))
	return model, nil
}

func (r *dnsRecordResource) findRecord(ctx context.Context, state dnsRecordModel) (*acsdk.RecordResponseDto, error) {
	zoneID := state.ZoneID.ValueString()
	// The records of one zone that read at the same time share one list.
	records, err := dnsRecordLists.get(ctx, zoneID, func(ctx context.Context) ([]*acsdk.RecordResponseDto, error) {
		tflog.Debug(ctx, "List the DNS records of the zone", map[string]any{"zone_id": zoneID})
		return collectPages(ctx,
			func(ctx context.Context, page, pageSize int) ([]*acsdk.RecordResponseDto, error) {
				list, err := r.client.DNSRecords.ListDNSRecords(ctx, &acsdk.ListDNSRecordsRequest{ZoneID: zoneID, Page: &page, PageSize: &pageSize})
				if err != nil {
					return nil, err
				}
				return list.Data, nil
			},
		)
	})
	if err != nil {
		return nil, err
	}
	return selectRecord(records, state)
}

// selectRecord returns the one record that the state describes, or nil when
// the zone has no such record.
//
// More than one match is an error, because a guess could put the wrong record
// in state, and the next apply would then delete that record. It occurs after
// an import with no priority, weight or port, when several MX or SRV records
// of the name have the same target. Two targets that differ only in letter
// case also match one state; the record with the exact spelling then wins.
func selectRecord(records []*acsdk.RecordResponseDto, state dnsRecordModel) (*acsdk.RecordResponseDto, error) {
	var matches, exact []*acsdk.RecordResponseDto
	for _, rec := range records {
		if rec == nil || !recordMatchesState(rec, state) {
			continue
		}
		matches = append(matches, rec)
		if rec.Content == state.Content.ValueString() {
			exact = append(exact, rec)
		}
	}
	switch {
	case len(matches) == 0:
		return nil, nil
	case len(matches) == 1:
		return matches[0], nil
	case len(exact) == 1:
		return exact[0], nil
	}

	recordType := state.Type.ValueString()
	problem := fmt.Sprintf("more than one %s record of the name %q matches the value %q",
		recordType, state.Name.ValueString(), state.Content.ValueString())
	switch {
	case usesWeightAndPort(recordType):
		return nil, fmt.Errorf("%s. To select one, add the priority, the weight and the port to the import ID: "+
			"`zoneId/name/%s/content/priority/weight/port`", problem, recordType)
	case usesPriority(recordType):
		return nil, fmt.Errorf("%s. To select one, add the priority to the import ID: "+
			"`zoneId/name/%s/content/priority`", problem, recordType)
	}
	return nil, fmt.Errorf("%s", problem)
}

// usesPriority reports whether the record type holds a priority. The API
// ignores a priority on each other type: a create accepts it, and the list
// does not return it.
func usesPriority(recordType string) bool {
	return recordType == "MX" || recordType == "SRV"
}

// usesWeightAndPort reports whether the record type holds a weight and a port.
func usesWeightAndPort(recordType string) bool {
	return recordType == "SRV"
}

// recordMatchesState reports whether a record from the API is the record that
// the state describes. The priority, the weight and the port count only for a
// type that holds them. A record with a different priority, weight or port is
// a different record: the API has no record id, so these values are the
// identity of the record.
func recordMatchesState(rec *acsdk.RecordResponseDto, state dnsRecordModel) bool {
	recordType := state.Type.ValueString()
	if rec.Type != recordType ||
		!sameRecordName(rec.Name, state.Name.ValueString()) ||
		!sameRecordContent(recordType, rec.Content, state.Content.ValueString()) {
		return false
	}
	if usesPriority(recordType) && !sameSelector(state.Priority, rec.Priority) {
		return false
	}
	if usesWeightAndPort(recordType) &&
		(!sameSelector(state.Weight, rec.Weight) || !sameSelector(state.Port, rec.Port)) {
		return false
	}
	return true
}

// sameRecordName reports whether two spellings are the same record name. The
// API stores a name in lower case.
func sameRecordName(a, b string) bool {
	return strings.EqualFold(a, b)
}

// sameRecordContent reports whether two spellings are the same record value.
// The API stores an IP address in its short form, a hostname with no final
// dot, and a TXT value with no outer quotation marks.
func sameRecordContent(recordType, a, b string) bool {
	if a == b {
		return true
	}
	switch recordType {
	case "A", "AAAA":
		addrA, errA := netip.ParseAddr(a)
		addrB, errB := netip.ParseAddr(b)
		return errA == nil && errB == nil && addrA == addrB
	case "CNAME", "MX", "NS", "SRV":
		return strings.EqualFold(strings.TrimSuffix(a, "."), strings.TrimSuffix(b, "."))
	case "TXT":
		return trimOuterQuotes(a) == trimOuterQuotes(b)
	}
	return false
}

// trimOuterQuotes removes one pair of quotation marks from around a value.
func trimOuterQuotes(s string) string {
	if len(s) >= 2 && strings.HasPrefix(s, `"`) && strings.HasSuffix(s, `"`) {
		return s[1 : len(s)-1]
	}
	return s
}

// sameSelector reports whether a number from the API agrees with the number in
// state. A null number in state agrees with each value: an import sets no
// priority, weight or port.
func sameSelector(want types.Int64, got *int) bool {
	if want.IsNull() || want.IsUnknown() {
		return true
	}
	return got != nil && int64(*got) == want.ValueInt64()
}

// deleteRecordBody makes the delete request for the one value that the state
// describes. Several MX or SRV values of a name can have the same target, so
// the priority, the weight and the port also select the value. A name holds
// one CNAME at most, and the API does not match its content: see Delete.
func deleteRecordBody(state dnsRecordModel) *acsdk.DeleteRecordBody {
	content := state.Content.ValueString()
	body := &acsdk.DeleteRecordBody{
		ZoneID:  state.ZoneID.ValueString(),
		Name:    state.Name.ValueString(),
		Type:    state.Type.ValueString(),
		Content: &content,
	}
	switch state.Type.ValueString() {
	case "MX":
		body.Priority = int64ToIntPtr(state.Priority)
	case "SRV":
		body.Priority = int64ToIntPtr(state.Priority)
		body.Weight = int64ToIntPtr(state.Weight)
		body.Port = int64ToIntPtr(state.Port)
	}
	return body
}

// recordModelForState makes the new state from the plan or the prior state,
// and from the record that the API returned for it.
//
// The name and the content keep the spelling of the plan or the state. The API
// can store a different spelling, for example lower case or the short form of
// an IPv6 address, and an equal value must not show as a change.
//
// The priority, the weight and the port come from the API only for a type that
// holds them. For each other type the API returns none, so the value of the
// plan or the state stays. A null value there would make each plan replace the
// record.
func recordModelForState(prior dnsRecordModel, rec *acsdk.RecordResponseDto) dnsRecordModel {
	recordType := prior.Type.ValueString()
	model := dnsRecordModel{
		ID: types.StringValue(dnsRecordID(prior.ZoneID.ValueString(), prior.Name.ValueString(),
			recordType, prior.Content.ValueString())),
		ZoneID:   prior.ZoneID,
		Name:     prior.Name,
		Type:     prior.Type,
		Content:  prior.Content,
		TTL:      types.Int64Value(int64(rec.TTL)),
		Priority: prior.Priority,
		Weight:   prior.Weight,
		Port:     prior.Port,
	}
	if usesPriority(recordType) {
		model.Priority = intPtrToInt64(rec.Priority)
	}
	if usesWeightAndPort(recordType) {
		model.Weight = intPtrToInt64(rec.Weight)
		model.Port = intPtrToInt64(rec.Port)
	}
	return model
}

func dnsRecordID(zoneID, name, recordType, content string) string {
	return fmt.Sprintf("%s/%s/%s/%s", zoneID, name, recordType, content)
}
