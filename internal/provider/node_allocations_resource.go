package provider

import (
	"context"
	"fmt"
	"net/netip"
	"slices"
	"strconv"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/setvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/Zaemong/terraform-provider-calagopus/internal/client"
)

var (
	_ resource.Resource                = (*nodeAllocationsResource)(nil)
	_ resource.ResourceWithConfigure   = (*nodeAllocationsResource)(nil)
	_ resource.ResourceWithImportState = (*nodeAllocationsResource)(nil)
	_ resource.ResourceWithModifyPlan  = (*nodeAllocationsResource)(nil)
)

func newNodeAllocationsResource() resource.Resource {
	return &nodeAllocationsResource{}
}

type nodeAllocationsResource struct {
	client *client.Client
}

type nodeAllocationsModel struct {
	ID          types.String `tfsdk:"id"`
	NodeUUID    types.String `tfsdk:"node_uuid"`
	IP          types.String `tfsdk:"ip"`
	IPAlias     types.String `tfsdk:"ip_alias"`
	Ports       types.Set    `tfsdk:"ports"`
	Allocations types.Map    `tfsdk:"allocations"`
}

// ipValidator accepts an IP address written the way the panel prints it, so the
// value in state always matches the panel.
type ipValidator struct{}

func (ipValidator) Description(context.Context) string {
	return "must be an IPv4 or IPv6 address in its shortest form"
}

func (v ipValidator) MarkdownDescription(ctx context.Context) string { return v.Description(ctx) }

func (ipValidator) ValidateString(_ context.Context, req validator.StringRequest, resp *validator.StringResponse) {
	if req.ConfigValue.IsNull() || req.ConfigValue.IsUnknown() {
		return
	}
	s := req.ConfigValue.ValueString()
	addr, err := netip.ParseAddr(s)
	if err != nil || addr.Zone() != "" {
		resp.Diagnostics.AddAttributeError(req.Path, "Invalid IP address",
			fmt.Sprintf("%q is not an IPv4 or IPv6 address.", s))
		return
	}
	if addr.String() != s {
		resp.Diagnostics.AddAttributeError(req.Path, "IP address not in its shortest form",
			fmt.Sprintf("Write %q as %q, the form the panel returns.", s, addr.String()))
	}
}

func allocationsID(node, ip string) string {
	return node + "/" + ip
}

func (r *nodeAllocationsResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_node_allocations"
}

func (r *nodeAllocationsResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Allocations are the IP and port pairs a node hands to servers. This resource " +
			"manages a set of ports on one IP of one node. Ports on the same IP that are not in " +
			"ports are left alone. A port that a server uses cannot be removed.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Description: "The node UUID and the IP, joined by a slash.",
				Computed:    true,
			},
			"node_uuid": schema.StringAttribute{
				Description:   "UUID of the node. Changing it replaces the allocations.",
				Required:      true,
				Validators:    []validator.String{uuidValidator()},
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			"ip": schema.StringAttribute{
				Description: "IP address Wings binds the ports to, such as 0.0.0.0 or 10.0.0.5. " +
					"Changing it moves the allocations to the new IP and keeps them on their servers.",
				Required:   true,
				Validators: []validator.String{ipValidator{}},
			},
			"ip_alias": schema.StringAttribute{
				Description: "Address shown to users in place of ip, such as play.example.com.",
				Optional:    true,
				Validators:  []validator.String{stringvalidator.LengthBetween(1, 255)},
			},
			"ports": schema.SetAttribute{
				Description: "Ports to allocate on the IP. Use toset(range(from, to + 1)) for a range.",
				Required:    true,
				ElementType: types.Int64Type,
				Validators: []validator.Set{
					setvalidator.SizeAtLeast(1),
					setvalidator.ValueInt64sAre(int64validator.Between(1, 65535)),
				},
			},
			"allocations": schema.MapAttribute{
				Description: "UUID of each allocation, keyed by port. Pass these to calagopus_server.",
				Computed:    true,
				ElementType: types.StringType,
			},
		},
	}
}

func (r *nodeAllocationsResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	c, diags := clientFromProviderData(req.ProviderData)
	resp.Diagnostics.Append(diags...)
	r.client = c
}

// ModifyPlan keeps id and allocations from state while the node, IP and ports stay
// the same, and marks them unknown otherwise.
func (r *nodeAllocationsResource) ModifyPlan(ctx context.Context, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse) {
	if req.Plan.Raw.IsNull() {
		return
	}
	var plan, state nodeAllocationsModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if req.State.Raw.IsNull() {
		return
	}
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if plan.NodeUUID.Equal(state.NodeUUID) && plan.IP.Equal(state.IP) {
		plan.ID = state.ID
		if plan.Ports.Equal(state.Ports) {
			plan.Allocations = state.Allocations
		}
	}
	resp.Diagnostics.Append(resp.Plan.Set(ctx, &plan)...)
}

func setPorts(ctx context.Context, s types.Set) ([]int64, diag.Diagnostics) {
	var ports []int64
	diags := s.ElementsAs(ctx, &ports, false)
	slices.Sort(ports)
	return ports, diags
}

// managedAllocations returns the allocations on the IP whose port is in ports.
// With a nil ports, as after an import, it returns every allocation on the IP.
func (r *nodeAllocationsResource) managedAllocations(ctx context.Context, node, ip string, ports []int64) ([]client.Allocation, error) {
	all, err := r.client.ListAllocations(ctx, node, ip)
	if err != nil {
		return nil, err
	}
	var out []client.Allocation
	for _, a := range all {
		if ports == nil || slices.Contains(ports, a.Port) {
			out = append(out, a)
		}
	}
	slices.SortFunc(out, func(a, b client.Allocation) int { return int(a.Port - b.Port) })
	return out, nil
}

// fromAPI fills the model from the allocations the resource manages.
func (m *nodeAllocationsModel) fromAPI(node, ip string, allocs []client.Allocation) diag.Diagnostics {
	var diags diag.Diagnostics
	m.ID = types.StringValue(allocationsID(node, ip))
	m.NodeUUID = types.StringValue(node)
	m.IP = types.StringValue(ip)

	ports := make([]attr.Value, 0, len(allocs))
	byPort := make(map[string]attr.Value, len(allocs))
	for _, a := range allocs {
		ports = append(ports, types.Int64Value(a.Port))
		byPort[strconv.FormatInt(a.Port, 10)] = types.StringValue(a.UUID)
	}
	var d diag.Diagnostics
	m.Ports, d = types.SetValue(types.Int64Type, ports)
	diags.Append(d...)
	m.Allocations, d = types.MapValue(types.StringType, byPort)
	diags.Append(d...)

	// The ports should share one alias. If one differs from the alias in state,
	// show that one, so the plan sets them all again.
	if len(allocs) > 0 {
		alias := allocs[0].IPAlias
		for _, a := range allocs {
			v := types.StringPointerValue(a.IPAlias)
			if !v.Equal(m.IPAlias) {
				alias = a.IPAlias
				break
			}
		}
		m.IPAlias = types.StringPointerValue(alias)
	}
	return diags
}

// checkFree returns an error naming the ports that already exist on the IP.
func (r *nodeAllocationsResource) checkFree(ctx context.Context, node, ip string, ports []int64) diag.Diagnostics {
	var diags diag.Diagnostics
	taken, err := r.managedAllocations(ctx, node, ip, ports)
	if err != nil {
		diags.AddError("Failed to read allocations", err.Error())
		return diags
	}
	if len(taken) > 0 {
		list := make([]string, len(taken))
		for i, a := range taken {
			list[i] = strconv.FormatInt(a.Port, 10)
		}
		diags.AddAttributeError(path.Root("ports"), "Ports already allocated",
			fmt.Sprintf("The node already has allocations on %s for ports %s. To manage the ports that "+
				"are already on the IP with Terraform, import them:\n\n  terraform import <address> %q",
				ip, strings.Join(list, ", "), allocationsID(node, ip)))
	}
	return diags
}

func (r *nodeAllocationsResource) create(ctx context.Context, node, ip string, alias *string, ports []int64) diag.Diagnostics {
	diags := r.checkFree(ctx, node, ip, ports)
	if diags.HasError() {
		return diags
	}
	if _, err := r.client.CreateAllocations(ctx, node, client.CreateAllocationsRequest{
		IP: ip, IPAlias: alias, Ports: ports,
	}); err != nil {
		diags.AddError("Failed to create allocations", err.Error())
	}
	return diags
}

func (r *nodeAllocationsResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan nodeAllocationsModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	ports, diags := setPorts(ctx, plan.Ports)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	node, ip := plan.NodeUUID.ValueString(), plan.IP.ValueString()

	resp.Diagnostics.Append(r.create(ctx, node, ip, stringPtr(plan.IPAlias), ports)...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(r.readInto(ctx, &plan, ports)...)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

// readInto reads the managed allocations back into m.
func (r *nodeAllocationsResource) readInto(ctx context.Context, m *nodeAllocationsModel, ports []int64) diag.Diagnostics {
	var diags diag.Diagnostics
	node, ip := m.NodeUUID.ValueString(), m.IP.ValueString()
	allocs, err := r.managedAllocations(ctx, node, ip, ports)
	if err != nil {
		diags.AddError("Failed to read allocations", err.Error())
		return diags
	}
	diags.Append(m.fromAPI(node, ip, allocs)...)
	return diags
}

func (r *nodeAllocationsResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state nodeAllocationsModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	var ports []int64
	if !state.Ports.IsNull() {
		p, diags := setPorts(ctx, state.Ports)
		resp.Diagnostics.Append(diags...)
		ports = p
	}
	if resp.Diagnostics.HasError() {
		return
	}

	node, ip := state.NodeUUID.ValueString(), state.IP.ValueString()
	allocs, err := r.managedAllocations(ctx, node, ip, ports)
	if client.IsNotFound(err) {
		resp.State.RemoveResource(ctx)
		return
	}
	if err != nil {
		resp.Diagnostics.AddError("Failed to read allocations", err.Error())
		return
	}
	if len(allocs) == 0 {
		resp.State.RemoveResource(ctx)
		return
	}
	resp.Diagnostics.Append(state.fromAPI(node, ip, allocs)...)
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *nodeAllocationsResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state nodeAllocationsModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	planPorts, d := setPorts(ctx, plan.Ports)
	resp.Diagnostics.Append(d...)
	statePorts, d := setPorts(ctx, state.Ports)
	resp.Diagnostics.Append(d...)
	if resp.Diagnostics.HasError() {
		return
	}
	node := plan.NodeUUID.ValueString()
	oldIP, newIP := state.IP.ValueString(), plan.IP.ValueString()

	current, err := r.managedAllocations(ctx, node, oldIP, statePorts)
	if err != nil {
		resp.Diagnostics.AddError("Failed to read allocations", err.Error())
		return
	}

	// Write the state that is true after a step fails, so the next plan starts from it.
	fail := func(summary, detail string, ip string, ports []int64) {
		resp.Diagnostics.AddError(summary, detail)
		m := plan
		m.IPAlias = state.IPAlias
		m.IP = types.StringValue(ip)
		m.NodeUUID = types.StringValue(node)
		if diags := r.readInto(ctx, &m, ports); !diags.HasError() {
			resp.Diagnostics.Append(resp.State.Set(ctx, &m)...)
		}
	}

	// 1. Move the remaining ports to the new IP and set the alias.
	var keep []string
	for _, a := range current {
		if slices.Contains(planPorts, a.Port) {
			keep = append(keep, a.UUID)
		}
	}
	if len(keep) > 0 && (oldIP != newIP || !plan.IPAlias.Equal(state.IPAlias)) {
		alias := client.FromPtr(stringPtr(plan.IPAlias))
		skipped, err := r.client.UpdateAllocations(ctx, node, keep, newIP, alias)
		if err != nil {
			fail("Failed to update allocations", err.Error(), oldIP, statePorts)
			return
		}
		if skipped > 0 {
			fail("Ports already allocated on the new IP",
				fmt.Sprintf("%d of the ports already exist on %s, so the panel did not move them.", skipped, newIP),
				oldIP, statePorts)
			return
		}
	}

	// 2. Delete the ports that left the set.
	var drop []string
	var dropPorts []string
	for _, a := range current {
		if !slices.Contains(planPorts, a.Port) {
			drop = append(drop, a.UUID)
			dropPorts = append(dropPorts, strconv.FormatInt(a.Port, 10))
		}
	}
	if len(drop) > 0 {
		skipped, err := r.client.DeleteAllocations(ctx, node, drop)
		if err != nil || skipped > 0 {
			detail := fmt.Sprintf("Some of ports %s are assigned to servers, and the panel does not delete them. "+
				"Remove them from the servers first.", strings.Join(dropPorts, ", "))
			if err != nil && !client.IsConflict(err) {
				detail = err.Error()
			}
			// The kept ports are on the new IP now. Ports that were not deleted stay in state.
			remaining := append(slices.Clone(planPorts), statePorts...)
			fail("Failed to delete allocations", detail, newIP, remaining)
			return
		}
	}

	// 3. Create the ports that joined the set.
	var add []int64
	for _, p := range planPorts {
		if !slices.Contains(statePorts, p) {
			add = append(add, p)
		}
	}
	if len(add) > 0 {
		if diags := r.create(ctx, node, newIP, stringPtr(plan.IPAlias), add); diags.HasError() {
			resp.Diagnostics.Append(diags...)
			m := plan
			if d := r.readInto(ctx, &m, statePorts); !d.HasError() {
				resp.Diagnostics.Append(resp.State.Set(ctx, &m)...)
			}
			return
		}
	}

	resp.Diagnostics.Append(r.readInto(ctx, &plan, planPorts)...)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *nodeAllocationsResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state nodeAllocationsModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	ports, d := setPorts(ctx, state.Ports)
	resp.Diagnostics.Append(d...)
	if resp.Diagnostics.HasError() {
		return
	}
	node := state.NodeUUID.ValueString()
	allocs, err := r.managedAllocations(ctx, node, state.IP.ValueString(), ports)
	if client.IsNotFound(err) {
		return
	}
	if err != nil {
		resp.Diagnostics.AddError("Failed to read allocations", err.Error())
		return
	}
	if len(allocs) == 0 {
		return
	}
	uuids := make([]string, len(allocs))
	for i, a := range allocs {
		uuids[i] = a.UUID
	}
	skipped, err := r.client.DeleteAllocations(ctx, node, uuids)
	switch {
	case err == nil && skipped == 0, client.IsNotFound(err):
	case err == nil || client.IsConflict(err):
		resp.Diagnostics.AddError("Allocations still assigned to servers",
			"The panel does not delete allocations that servers use. It deleted the others. "+
				"Remove the allocations from the servers, or delete the servers, first.")
	default:
		resp.Diagnostics.AddError("Failed to delete allocations", err.Error())
	}
}

// ImportState takes "<node UUID or name>/<ip>" and imports every port on that IP.
func (r *nodeAllocationsResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	nodeID, ip, ok := strings.Cut(req.ID, "/")
	if !ok || nodeID == "" || ip == "" {
		resp.Diagnostics.AddError("Invalid import ID",
			fmt.Sprintf("Expected <node UUID or name>/<ip>, such as my-node/0.0.0.0, got %q.", req.ID))
		return
	}
	if addr, err := netip.ParseAddr(ip); err == nil {
		ip = addr.String()
	}
	node, diags := resolveImportID(ctx, nodeID, "node", r.client.FindNodeByName,
		func(n *client.Node) string { return n.UUID })
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), allocationsID(node, ip))...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("node_uuid"), node)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("ip"), ip)...)
}
