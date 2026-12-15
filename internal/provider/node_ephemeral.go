package provider

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"strconv"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/ephemeral"
	"github.com/hashicorp/terraform-plugin-framework/ephemeral/schema"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/Zaemong/terraform-provider-calagopus/internal/client"
)

// wingsDefaultPort is WINGS_DEFAULT_PORT in frontend/src/lib/domain/node.ts.
const wingsDefaultPort = 8080

var (
	_ ephemeral.EphemeralResource              = (*nodeTokenEphemeralResource)(nil)
	_ ephemeral.EphemeralResourceWithConfigure = (*nodeTokenEphemeralResource)(nil)
	_ ephemeral.EphemeralResource              = (*nodeConfigurationEphemeralResource)(nil)
	_ ephemeral.EphemeralResourceWithConfigure = (*nodeConfigurationEphemeralResource)(nil)
)

// nodeTokenError turns an error from the node or token endpoints into a diagnostic.
func nodeTokenError(diags *diag.Diagnostics, nodeUUID string, err error) {
	switch {
	case client.IsNotFound(err):
		diags.AddAttributeError(path.Root("node_uuid"), "Node not found",
			fmt.Sprintf("No node has UUID %q.", nodeUUID))
	case client.IsForbidden(err):
		diags.AddError("Missing permission",
			"Reading the node token needs the nodes.read and nodes.read-token admin permissions. "+err.Error())
	default:
		diags.AddError("Failed to read the node token", err.Error())
	}
}

// --- calagopus_node_token ---

func newNodeTokenEphemeralResource() ephemeral.EphemeralResource {
	return &nodeTokenEphemeralResource{}
}

type nodeTokenEphemeralResource struct {
	client *client.Client
}

type nodeTokenModel struct {
	NodeUUID types.String `tfsdk:"node_uuid"`
	TokenID  types.String `tfsdk:"token_id"`
	Token    types.String `tfsdk:"token"`
}

func (r *nodeTokenEphemeralResource) Metadata(_ context.Context, req ephemeral.MetadataRequest, resp *ephemeral.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_node_token"
}

func (r *nodeTokenEphemeralResource) Schema(_ context.Context, _ ephemeral.SchemaRequest, resp *ephemeral.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Reads the token Wings uses to talk to the panel, without storing it in the plan or state. " +
			"Needs Terraform 1.10 or later and the nodes.read-token admin permission. Reading does not change the token.",
		Attributes: map[string]schema.Attribute{
			"node_uuid": schema.StringAttribute{
				Description: "UUID of the node.",
				Required:    true,
				Validators:  []validator.String{uuidValidator()},
			},
			"token_id": schema.StringAttribute{
				Description: "Public half of the token, token_id in the Wings configuration.",
				Computed:    true,
			},
			"token": schema.StringAttribute{
				Description: "Secret half of the token, token in the Wings configuration.",
				Computed:    true,
				Sensitive:   true,
			},
		},
	}
}

func (r *nodeTokenEphemeralResource) Configure(_ context.Context, req ephemeral.ConfigureRequest, resp *ephemeral.ConfigureResponse) {
	c, diags := clientFromProviderData(req.ProviderData)
	resp.Diagnostics.Append(diags...)
	r.client = c
}

func (r *nodeTokenEphemeralResource) Open(ctx context.Context, req ephemeral.OpenRequest, resp *ephemeral.OpenResponse) {
	var cfg nodeTokenModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &cfg)...)
	if resp.Diagnostics.HasError() {
		return
	}

	tok, err := r.client.GetNodeToken(ctx, cfg.NodeUUID.ValueString())
	if err != nil {
		nodeTokenError(&resp.Diagnostics, cfg.NodeUUID.ValueString(), err)
		return
	}
	cfg.TokenID = types.StringValue(tok.TokenID)
	cfg.Token = types.StringValue(tok.Token)
	resp.Diagnostics.Append(resp.Result.Set(ctx, &cfg)...)
}

// --- calagopus_node_configuration ---

func newNodeConfigurationEphemeralResource() ephemeral.EphemeralResource {
	return &nodeConfigurationEphemeralResource{}
}

type nodeConfigurationEphemeralResource struct {
	client *client.Client
}

type nodeConfigurationModel struct {
	NodeUUID    types.String `tfsdk:"node_uuid"`
	Remote      types.String `tfsdk:"remote"`
	APIPort     types.Int64  `tfsdk:"api_port"`
	SFTPPort    types.Int64  `tfsdk:"sftp_port"`
	TokenID     types.String `tfsdk:"token_id"`
	Token       types.String `tfsdk:"token"`
	ConfigYAML  types.String `tfsdk:"config_yaml"`
	JoinCommand types.String `tfsdk:"join_command"`
}

func (r *nodeConfigurationEphemeralResource) Metadata(_ context.Context, req ephemeral.MetadataRequest, resp *ephemeral.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_node_configuration"
}

func (r *nodeConfigurationEphemeralResource) Schema(_ context.Context, _ ephemeral.SchemaRequest, resp *ephemeral.SchemaResponse) {
	port := []validator.Int64{int64validator.Between(1, 65535)}
	resp.Schema = schema.Schema{
		Description: "Builds the initial Wings configuration of a node, the one the panel shows under " +
			"Configuration > Initial setup, without storing it in the plan or state. It holds the node token, so it " +
			"needs Terraform 1.10 or later and the nodes.read-token admin permission. Wings fills in every other " +
			"setting with its defaults. This is not the live configuration of a running Wings.",
		Attributes: map[string]schema.Attribute{
			"node_uuid": schema.StringAttribute{
				Description: "UUID of the node.",
				Required:    true,
				Validators:  []validator.String{uuidValidator()},
			},
			"remote": schema.StringAttribute{
				Description: "Panel URL Wings connects to. The configuration keeps only its scheme, host and port. " +
					"Defaults to the origin of the provider url; set it when Wings reaches the panel at another address.",
				Optional: true,
				Computed: true,
			},
			"api_port": schema.Int64Attribute{
				Description: "Port the Wings API listens on. Defaults to the port in the node's url, or 8080 when the url has none.",
				Optional:    true,
				Computed:    true,
				Validators:  port,
			},
			"sftp_port": schema.Int64Attribute{
				Description: "Port the Wings SFTP server listens on. Defaults to the node's sftp_port.",
				Optional:    true,
				Computed:    true,
				Validators:  port,
			},
			"token_id": schema.StringAttribute{
				Description: "Public half of the node token.",
				Computed:    true,
			},
			"token": schema.StringAttribute{
				Description: "Secret half of the node token.",
				Computed:    true,
				Sensitive:   true,
			},
			"config_yaml": schema.StringAttribute{
				Description: "Contents of the Wings configuration file, /etc/pterodactyl/config.yml.",
				Computed:    true,
				Sensitive:   true,
			},
			"join_command": schema.StringAttribute{
				Description: "Command that writes the same configuration on the Wings host: " +
					"calagopus-wings configure --join-data <config_yaml in base64>.",
				Computed:  true,
				Sensitive: true,
			},
		},
	}
}

func (r *nodeConfigurationEphemeralResource) Configure(_ context.Context, req ephemeral.ConfigureRequest, resp *ephemeral.ConfigureResponse) {
	c, diags := clientFromProviderData(req.ProviderData)
	resp.Diagnostics.Append(diags...)
	r.client = c
}

func (r *nodeConfigurationEphemeralResource) Open(ctx context.Context, req ephemeral.OpenRequest, resp *ephemeral.OpenResponse) {
	var cfg nodeConfigurationModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &cfg)...)
	if resp.Diagnostics.HasError() {
		return
	}

	remoteRaw := r.client.BaseURL().String()
	if !cfg.Remote.IsNull() {
		remoteRaw = cfg.Remote.ValueString()
	}
	remote, err := urlOrigin(remoteRaw)
	if err != nil {
		resp.Diagnostics.AddAttributeError(path.Root("remote"), "Invalid remote", err.Error())
		return
	}

	nodeUUID := cfg.NodeUUID.ValueString()
	n, err := r.client.GetNode(ctx, nodeUUID)
	if err != nil {
		nodeTokenError(&resp.Diagnostics, nodeUUID, err)
		return
	}
	tok, err := r.client.GetNodeToken(ctx, nodeUUID)
	if err != nil {
		nodeTokenError(&resp.Diagnostics, nodeUUID, err)
		return
	}

	if cfg.APIPort.IsNull() {
		cfg.APIPort = types.Int64Value(explicitPortOr(n.URL, wingsDefaultPort))
	}
	if cfg.SFTPPort.IsNull() {
		cfg.SFTPPort = types.Int64Value(n.SFTPPort)
	}
	yaml := wingsConfigYAML(n.UUID, tok, cfg.APIPort.ValueInt64(), cfg.SFTPPort.ValueInt64(), remote)

	if cfg.Remote.IsNull() {
		// A configured value must come back unchanged, so only the default is set.
		cfg.Remote = types.StringValue(remote)
	}
	cfg.TokenID = types.StringValue(tok.TokenID)
	cfg.Token = types.StringValue(tok.Token)
	cfg.ConfigYAML = types.StringValue(yaml)
	cfg.JoinCommand = types.StringValue("calagopus-wings configure --join-data " +
		base64.StdEncoding.EncodeToString([]byte(yaml)))
	resp.Diagnostics.Append(resp.Result.Set(ctx, &cfg)...)
}

// wingsConfigYAML returns the configuration getNodeConfiguration in
// frontend/src/lib/domain/node.ts builds, with the keys in the same order.
// Strings are written as JSON strings, which YAML reads as double-quoted scalars.
func wingsConfigYAML(nodeUUID string, tok *client.NodeToken, apiPort, sftpPort int64, remote string) string {
	q := func(s string) string {
		b, _ := json.Marshal(s)
		return string(b)
	}
	var b strings.Builder
	fmt.Fprintf(&b, "uuid: %s\n", q(nodeUUID))
	fmt.Fprintf(&b, "token_id: %s\n", q(tok.TokenID))
	fmt.Fprintf(&b, "token: %s\n", q(tok.Token))
	b.WriteString("api:\n")
	fmt.Fprintf(&b, "  port: %d\n", apiPort)
	b.WriteString("  disable_openapi_docs: true\n")
	b.WriteString("  upload_limit: 0\n")
	b.WriteString("system:\n")
	b.WriteString("  sftp:\n")
	fmt.Fprintf(&b, "    bind_port: %d\n", sftpPort)
	fmt.Fprintf(&b, "remote: %s\n", q(remote))
	return b.String()
}

// urlOrigin returns the origin of an http or https URL the way browsers
// serialize it: lower-case scheme and host, and no default port.
func urlOrigin(raw string) (string, error) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil {
		return "", fmt.Errorf("%q is not a URL: %w", raw, err)
	}
	scheme := strings.ToLower(u.Scheme)
	if (scheme != "http" && scheme != "https") || u.Hostname() == "" {
		return "", errors.New("must be an http:// or https:// URL with a host, got " + strconv.Quote(raw))
	}
	host := strings.ToLower(u.Hostname())
	if strings.Contains(host, ":") {
		host = "[" + host + "]"
	}
	if p := u.Port(); p != "" && !(scheme == "http" && p == "80") && !(scheme == "https" && p == "443") {
		host += ":" + p
	}
	return scheme + "://" + host, nil
}

// explicitPortOr returns the port written in raw, or fallback when raw has none.
// The panel drops default ports when it stores a node URL, like getUrlPortOr in
// frontend/src/lib/network/url.ts sees them.
func explicitPortOr(raw string, fallback int64) int64 {
	u, err := url.Parse(raw)
	if err != nil {
		return fallback
	}
	p, err := strconv.ParseInt(u.Port(), 10, 64)
	if err != nil {
		return fallback
	}
	return p
}
